package bot

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/overwatch"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

// Overwatch: a demo sobe pelo site (com o link pessoal que sai daqui), o cartão do caso vai para os
// grupos assinados e a matilha vota nos botões. Quem fecha o caso no prazo é watchCases, que roda
// só na líder e retoma sozinho depois de um reinício: tudo o que falta fazer está no overwatch.json.

const (
	owStart = "overwatch"
	// owEvery é de quanto em quanto tempo a bot procura caso novo e caso vencido.
	owEvery  = 15 * time.Second
	owRefuse = "Só quem é da matilha vota e manda demo, e eu não achei você na lista. Manda /eusou com o seu nick no meu privado."
)

// botões: callback "ow:<id>:<c|d|l>", bem abaixo dos 64 bytes do Telegram.
var owKeys = map[string]string{"c": overwatch.Cheater, "d": overwatch.Doubt, "l": overwatch.Clean}

func owKey(v string) string {
	for k, x := range owKeys {
		if x == v {
			return k
		}
	}
	return ""
}

// NudgeCases faz a bot olhar os casos agora, sem esperar a próxima volta. Não bloqueia.
func (b *Bot) NudgeCases() {
	if b.owNudge == nil {
		return
	}
	select {
	case b.owNudge <- struct{}{}:
	default:
	}
}

func (b *Bot) watchCases(ctx context.Context) {
	for {
		b.syncCases(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-b.owNudge:
		case <-time.After(owEvery):
		}
	}
}

// syncCases fecha o que venceu, posta o cartão do caso novo e anuncia o veredito do que fechou.
func (b *Bot) syncCases(ctx context.Context, now time.Time) {
	if b.Cases == nil {
		return
	}
	closed, err := b.Cases.Sweep(now)
	if err != nil {
		b.Log.Warn("overwatch: não consegui fechar os casos vencidos", "err", err)
	}
	if closed > 0 {
		b.changedCases()
	}
	groups := b.groupChats()
	for _, c := range b.Cases.List() {
		switch {
		case c.Voting(now):
			b.postCase(ctx, c, groups)
		case !c.Open() && !c.Announced:
			b.announceCase(ctx, c)
		}
	}
}

func (b *Bot) groupChats() []int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []int64
	for id := range b.state.Chats {
		if id < 0 {
			out = append(out, id)
		}
	}
	return out
}

func (b *Bot) changedCases() {
	if b.OnCases != nil {
		b.OnCases()
	}
}

func (b *Bot) caseURL(c overwatch.Case) string { return b.Site + "/overwatch/" + c.ID }

// postCase manda o cartão para os grupos que ainda não têm e guarda cada mensagem assim que o envio
// dá certo. Grupo que falhou tenta de novo na próxima volta.
func (b *Bot) postCase(ctx context.Context, c overwatch.Case, groups []int64) {
	for _, g := range groups {
		if _, ok := c.Msgs[g]; ok {
			continue
		}
		shown := c.Tally()
		id := b.sendOutID(ctx, g, b.caseCard(c, time.Now()), 0)
		if id == 0 {
			continue
		}
		saved, err := b.Cases.Update(c.ID, func(x *overwatch.Case) error {
			if x.Msgs == nil {
				x.Msgs = map[int64]int64{}
			}
			x.Msgs[g] = id
			return nil
		})
		if err != nil {
			b.Log.Warn("overwatch: não consegui guardar o cartão", "caso", c.ID, "err", err)
			continue
		}
		// Um voto gravado entre o envio e esta gravação não achou este cartão para editar:
		// ele sai aqui com a contagem certa.
		if saved.Tally() != shown {
			if err := b.TG.Edit(ctx, g, id, b.caseCard(saved, time.Now())); err != nil {
				b.Log.Info("overwatch: não deu para atualizar o cartão", "err", err)
			}
		}
		c = saved
	}
	b.discordCase(ctx, c, dcCaseNew)
}

// announceCase troca o cartão pelo resultado e responde nele com o veredito.
func (b *Bot) announceCase(ctx context.Context, c overwatch.Case) {
	if _, err := b.Cases.Update(c.ID, func(x *overwatch.Case) error {
		x.Announced = true
		return nil
	}); err != nil {
		b.Log.Warn("overwatch: não consegui marcar o anúncio", "caso", c.ID, "err", err)
		return
	}
	o := b.caseCard(c, time.Now())
	for chat, msg := range c.Msgs {
		if err := b.TG.Edit(ctx, chat, msg, o); err != nil {
			b.Log.Info("overwatch: não deu para editar o cartão", "err", err)
		}
		b.send(ctx, chat, verdictText(c, b.caseURL(c)), msg)
	}
	b.discordCase(ctx, c, dcCaseDone)
}

func verdictText(c overwatch.Case, link string) string {
	t := c.Tally()
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>Overwatch: caso de %s encerrado</b>\n", esc(c.Suspect))
	if c.Result == "" {
		if t.Total() == 0 {
			sb.WriteString("Ninguém votou, então o caso fechou sem veredito.")
		} else {
			fmt.Fprintf(&sb, "Deu empate em %d votos, então o caso fechou sem veredito.", t.Total())
		}
	} else {
		fmt.Fprintf(&sb, "Veredito: <b>%s</b> (%d de %d votos).", overwatch.Label(c.Result), t.Of(c.Result), t.Total())
	}
	sb.WriteString("\nA demo foi apagada; o resultado fica no site:\n" + link)
	return sb.String()
}

// caseCard é o cartão do caso no grupo: aberto com os botões de voto, fechado com o veredito.
func (b *Bot) caseCard(c overwatch.Case, now time.Time) Out {
	return Out{Text: caseText(c, b.currentView(), now), KB: b.caseKB(c, now)}
}

func caseText(c overwatch.Case, v *stats.View, now time.Time) string {
	var sb strings.Builder
	sb.WriteString("<b>Overwatch</b> · caso #" + c.ID + "\n")
	fmt.Fprintf(&sb, "Suspeito: <b>%s</b>\n", esc(c.Suspect))
	var mi *stats.MatchInfo
	if v != nil && c.Match != "" {
		mi = v.Matches[c.Match]
	}
	switch {
	case mi != nil:
		sb.WriteString("Partida: " + matchLine(v, c.Match, mi) + "\n")
	case c.Match != "":
		fmt.Fprintf(&sb, "Partida: <code>%s</code>\n", esc(c.Match))
	}
	if c.Map != "" && mi == nil {
		fmt.Fprintf(&sb, "Mapa: %s\n", esc(web.MapName(c.Map)))
	}
	if c.Rounds != "" {
		fmt.Fprintf(&sb, "Onde olhar: %s\n", esc(c.Rounds))
	}
	if c.Note != "" {
		fmt.Fprintf(&sb, "<i>%s</i>\n", esc(c.Note))
	}
	fmt.Fprintf(&sb, "Enviado por %s\n\n", esc(c.ByName))
	t := c.Tally()
	if c.Open() {
		fmt.Fprintf(&sb, "Votos: Cheater %d · Na dúvida %d · Limpo %d\n", t.Cheater, t.Doubt, t.Clean)
		fmt.Fprintf(&sb, "Vota quem é da matilha, um voto por pessoa (dá para trocar). Fecha em %s.", c.Deadline.In(brt).Format("02/01 às 15:04"))
		return sb.String()
	}
	fmt.Fprintf(&sb, "Veredito: <b>%s</b>\n", overwatch.Label(c.Result))
	fmt.Fprintf(&sb, "Votos: Cheater %d · Na dúvida %d · Limpo %d\nVotação encerrada; a demo foi apagada.", t.Cheater, t.Doubt, t.Clean)
	return sb.String()
}

func (b *Bot) caseKB(c overwatch.Case, now time.Time) Keyboard {
	link := []Button{{Text: "Ver o caso no site", URL: b.caseURL(c)}}
	if !c.Voting(now) {
		return Keyboard{link}
	}
	t := c.Tally()
	var row []Button
	for _, v := range overwatch.Verdicts {
		row = append(row, Button{Text: fmt.Sprintf("%s (%d)", overwatch.Label(v), t.Of(v)), Data: "ow:" + c.ID + ":" + owKey(v)})
	}
	return Keyboard{row, {{Text: "Link da demo no privado", Data: "od:" + c.ID}}, link}
}

// demoURL é o link pessoal de download da demo: vale para esse caso, por overwatch.DemoTTL.
func (b *Bot) demoURL(c overwatch.Case, user int64, now time.Time) string {
	tok := b.Subs.SignFor(overwatch.DemoPass, user, c.ID, now.Add(overwatch.DemoTTL))
	return b.caseURL(c) + "/demo?t=" + url.QueryEscape(tok)
}

// caseDemo é o clique em "Link da demo no privado": manda o link pessoal no privado de quem é da
// matilha. Quem nunca abriu o privado da bot recebe o aviso para abrir antes.
func (b *Bot) caseDemo(ctx context.Context, q *CallbackQuery, id string) string {
	if b.Cases == nil || b.Subs == nil || q.From == nil {
		return ""
	}
	v := b.currentView()
	if v == nil {
		return loadingText
	}
	if b.markerFor(v, q.From) == nil {
		return owRefuse
	}
	now := time.Now()
	c, ok := b.Cases.Get(id)
	if !ok || !c.Voting(now) {
		return "A votação desse caso já fechou e a demo foi apagada."
	}
	o := Out{Text: fmt.Sprintf("Demo do caso de <b>%s</b>. O link é só seu e vale 2 horas.", esc(c.Suspect)),
		KB: Keyboard{{{Text: "Baixar a demo", URL: b.demoURL(c, q.From.ID, now)}}}}
	if _, err := b.TG.SendOut(ctx, q.From.ID, o, 0); err != nil {
		return "Não consegui te mandar no privado. Abre o privado comigo, toca em Começar e clica de novo."
	}
	return "Mandei o link da demo no seu privado."
}

// caseVote é o clique num botão de voto. Devolve o aviso que aparece para quem clicou.
func (b *Bot) caseVote(ctx context.Context, q *CallbackQuery, arg string) string {
	if b.Cases == nil || q.From == nil {
		return ""
	}
	id, key, _ := strings.Cut(arg, ":")
	verdict, ok := owKeys[key]
	if !ok {
		return ""
	}
	v := b.currentView()
	if v == nil {
		return loadingText
	}
	if b.markerFor(v, q.From) == nil {
		return owRefuse
	}
	c, changed, err := b.Cases.Vote(id, q.From.ID, verdict, time.Now())
	switch {
	case errors.Is(err, overwatch.ErrOwnCase):
		return "Você abriu esse caso; o veredito fica com o resto da matilha."
	case errors.Is(err, overwatch.ErrClosed):
		return "A votação desse caso já fechou."
	case errors.Is(err, overwatch.ErrNotFound):
		return "Não achei esse caso."
	case err != nil:
		b.Log.Warn("overwatch: não consegui gravar o voto", "caso", id, "err", err)
		return "Não consegui guardar o voto agora. Tenta de novo."
	}
	if !changed {
		return "Seu voto já está em " + overwatch.Label(verdict) + "."
	}
	b.changedCases()
	o := b.caseCard(c, time.Now())
	for chat, msg := range c.Msgs {
		if err := b.TG.Edit(ctx, chat, msg, o); err != nil {
			b.Log.Info("overwatch: não deu para atualizar o cartão", "err", err)
		}
	}
	b.discordCase(ctx, c, dcCaseEdit)
	return "Voto registrado: " + overwatch.Label(verdict)
}

// cmdOverwatch é o /overwatch: no privado dá o link do formulário; no grupo leva para o privado.
func (b *Bot) cmdOverwatch(ctx context.Context, m *Message, v *stats.View) {
	if b.Cases == nil || b.Subs == nil {
		b.send(ctx, m.Chat.ID, "O Overwatch está desligado agora.", m.MessageID)
		return
	}
	list := Button{Text: "Ver os casos", URL: b.Site + "/overwatch"}
	if m.Chat.Type != "private" {
		o := Out{Text: "<b>Overwatch</b>\nViu algo estranho numa partida? Me chama no privado com /overwatch, sobe a demo pelo site e a matilha vota aqui por 7 dias.", KB: Keyboard{{list}}}
		if dl := b.deepLink(owStart); dl != "" {
			o.KB = Keyboard{{{Text: "Mandar demo no privado", URL: dl}, list}}
		}
		b.sendOut(ctx, m.Chat.ID, o, m.MessageID)
		return
	}
	if v == nil {
		b.send(ctx, m.Chat.ID, loadingText, m.MessageID)
		return
	}
	who := b.markerFor(v, m.From)
	if who == nil {
		b.send(ctx, m.Chat.ID, owRefuse, m.MessageID)
		return
	}
	text := "<b>Overwatch</b>\n" +
		"• Abre o formulário no botão abaixo e sobe a demo (.dem, ou compactada em .zst, .bz2 ou .gz, até " + strconv.FormatInt(b.Cases.Max>>20, 10) + " MB). O link vale 2 horas e é só seu.\n" +
		"• Diz quem é o suspeito e, se der, a partida e as rodadas para olhar.\n" +
		"• O caso sai nos grupos com os botões Cheater, Na dúvida e Limpo. Em 7 dias fecha pela maioria, a demo é apagada e fica só o resultado.\n" +
		fmt.Sprintf("Cada pessoa tem até %d casos em votação.", overwatch.PerUser)
	// O link leva o nome na matilha, não o @: é ele que aparece no site como quem mandou.
	now := time.Now()
	tok := b.Subs.SignFor(owStart, m.From.ID, who.Name, now.Add(passTTL))
	kb := Keyboard{{{Text: "Abrir o formulário", URL: b.Site + "/overwatch/enviar?t=" + url.QueryEscape(tok)}}}
	// Os casos em votação vêm com o link pessoal da demo, que vale 2 horas.
	n := 0
	for _, c := range b.Cases.List() {
		if !c.Voting(now) || c.File == "" {
			continue
		}
		if n == 0 {
			text += "\n\nEm votação agora (os links da demo valem 2 horas):"
		}
		if n++; n > 5 {
			break
		}
		text += "\n• " + esc(c.Suspect)
		kb = append(kb, []Button{{Text: "Demo: " + c.Suspect, URL: b.demoURL(c, m.From.ID, now)}})
	}
	b.sendOut(ctx, m.Chat.ID, Out{Text: text, KB: append(kb, []Button{list})}, 0)
}
