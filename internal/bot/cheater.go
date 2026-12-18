package bot

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

// Marcar uma partida como "tinha cheater" é uma escrita, e o site só aceita GET. Por isso o botão da
// partida leva para cá: t.me/<bot>?start=cheat_<id>. Quem decide é o Telegram, que diz quem clicou.
// Só marca quem é da matilha: quem tem o campo `telegram` em friends.json batendo com o @ ou o id,
// ou quem se ligou a um nick da matilha pelo /eusou.
const (
	cheatStart  = "cheat_"
	markBurst   = 10
	markWindow  = 10 * time.Minute
	listMax     = 8
	refuseText  = "Só quem é da matilha marca partida, e eu não achei você na lista. Manda /eusou com o seu nick aqui no privado, ou pede pro Zuza pôr seu @ na lista."
	loadingText = "Ainda tô buscando os dados no Leetify. Tenta de novo em um minuto."
	privateOnly = "Isso eu só faço no privado, pra não encher o grupo. Me chama no direto."
)

// SetView troca a view que a bot usa sem disparar os avisos automáticos de OnView. Serve para a
// bot responder logo depois de subir, com o cache do disco, e para ver na hora uma partida
// recém-marcada. O publish do main é serializado, então a view que chega aqui é sempre a mais nova.
func (b *Bot) SetView(v *stats.View) {
	b.mu.Lock()
	b.view = v
	b.mu.Unlock()
}

// markerFor devolve quem da matilha é esse usuário do Telegram, ou nil. O friends.json manda;
// sem ele, vale o vínculo do /eusou (convidado não marca).
func (b *Bot) markerFor(v *stats.View, u *User) *stats.Player {
	if v == nil || u == nil {
		return nil
	}
	if isDCUser(u.ID) {
		if p := v.ByID[b.dcLinked(u.ID)]; p != nil && !p.Guest {
			return p
		}
		return nil
	}
	if p := friendFor(v, u); p != nil {
		return p
	}
	b.mu.Lock()
	var id string
	if b.state != nil {
		id = b.state.Links[strconv.FormatInt(u.ID, 10)]
	}
	b.mu.Unlock()
	if p := v.ByID[id]; p != nil && !p.Guest {
		return p
	}
	return nil
}

// friendFor acha o jogador pelo campo `telegram` do friends.json.
func friendFor(v *stats.View, u *User) *stats.Player {
	for _, p := range v.Players {
		t := p.Telegram
		if t == "" {
			continue
		}
		if t[0] >= '0' && t[0] <= '9' {
			if t == strconv.FormatInt(u.ID, 10) {
				return p
			}
		} else if u.Username != "" && strings.EqualFold(t, u.Username) {
			return p
		}
	}
	return nil
}

func (b *Bot) allowMark(user int64, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.markHits == nil {
		b.markHits = map[int64][]time.Time{}
	}
	var kept []time.Time
	for _, at := range b.markHits[user] {
		if now.Sub(at) < markWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) >= markBurst {
		b.markHits[user] = kept
		return false
	}
	b.markHits[user] = append(kept, now)
	return true
}

func (b *Bot) currentView() *stats.View {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.view
}

// askCheater responde ao start do botão da partida: mostra a partida e pede confirmação.
func (b *Bot) askCheater(ctx context.Context, m *Message, id string) {
	if m == nil || m.From == nil || b.Marks == nil {
		return
	}
	if m.Chat.Type != "private" {
		return
	}
	b.sendOut(ctx, m.Chat.ID, b.cheaterAsk(m.From, id), 0)
}

// cheaterAsk é a confirmação de marcar (ou desmarcar) a partida.
func (b *Bot) cheaterAsk(u *User, id string) Out {
	v := b.currentView()
	if v == nil {
		return Out{Text: loadingText}
	}
	if b.markerFor(v, u) == nil {
		return Out{Text: refuseText}
	}
	if !store.MatchIDPattern.MatchString(id) {
		return Out{Text: "Esse link de partida não está certo. Abre de novo pelo botão no site."}
	}
	marked := b.Marks.Has(id)
	mi := v.Matches[id]
	if mi == nil && !marked {
		return Out{Text: "Não achei essa partida no histórico da matilha. Ela pode ter saído da janela do Leetify."}
	}
	if mi != nil && len(mi.Auto) > 0 {
		// A detecção automática tirou a partida (com ou sem marca manual junto). Liberar devolve à conta.
		return Out{
			Text: matchLine(v, id, mi) + "\n\nA detecção automática tirou essa partida da conta: " + esc(mi.AutoText()) +
				". Não era cheater? Liberando, ela volta para a contagem de " + namesOf(v, mi) + " e a Nota do Grupo é recalculada.",
			KB: Keyboard{{{Text: "Liberar", Data: "um:" + id}, {Text: "Cancelar", Data: "nx:" + id}}},
		}
	}
	if marked {
		return Out{
			Text: matchLine(v, id, mi) + "\n\nEssa partida está marcada como <b>tinha cheater</b> e fora da conta. Quer desmarcar? Ela volta para as estatísticas e a Nota do Grupo é recalculada.",
			KB:   Keyboard{{{Text: "Desmarcar", Data: "um:" + id}, {Text: "Cancelar", Data: "nx:" + id}}},
		}
	}
	return Out{
		Text: matchLine(v, id, mi) + "\n\nMarcar como <b>partida com cheater</b>? Ela sai da contagem de " + namesOf(v, mi) +
			" e a Nota do Grupo é recalculada. Dá para desfazer depois.",
		KB: Keyboard{{{Text: "Marcar", Data: "mk:" + id}, {Text: "Cancelar", Data: "nx:" + id}}},
	}
}

// cheaterCallback executa o clique em Marcar, Desmarcar ou Cancelar.
func (b *Bot) cheaterCallback(ctx context.Context, q *CallbackQuery, kind, id string) {
	if b.Marks == nil || q.Message == nil {
		return
	}
	chat := q.Message.Chat.ID
	if q.Message.Chat.Type != "private" {
		return
	}
	b.sendOut(ctx, chat, b.cheaterAct(q.From, kind, id), 0)
}

// cheaterAct marca, desmarca ou cancela, e devolve a resposta.
func (b *Bot) cheaterAct(u *User, kind, id string) Out {
	if kind == "nx" {
		return Out{Text: "Beleza, deixei como estava."}
	}
	v := b.currentView()
	if v == nil {
		return Out{Text: loadingText}
	}
	who := b.markerFor(v, u)
	if who == nil {
		return Out{Text: refuseText}
	}
	if !store.MatchIDPattern.MatchString(id) {
		return Out{Text: "Esse link de partida não é válido."}
	}
	if !b.allowMark(u.ID, time.Now()) {
		return Out{Text: "Muita marcação de uma vez. Espera um pouco e tenta de novo."}
	}
	mi := v.Matches[id]
	switch kind {
	case "mk":
		if mi == nil {
			return Out{Text: "Não achei essa partida no histórico da matilha."}
		}
		changed, err := b.Marks.Set(id, who.Name, time.Now())
		if err != nil {
			b.Log.Error("não consegui gravar a marca de cheater", "err", err)
			return Out{Text: writeFailText(err, "gravar a marca")}
		}
		if !changed {
			return Out{Text: "Essa partida já estava marcada."}
		}
		b.Log.Info("partida marcada com cheater", "partida", id, "por", who.Name)
		b.refresh()
		return Out{
			Text: matchLine(b.currentView(), id, mi) + "\n\nMarcada. Ela saiu da conta de " + namesOf(v, mi) + " e a nota foi recalculada.",
			KB:   Keyboard{{{Text: "Desfazer", Data: "um:" + id}, {Text: "Ver no site", URL: b.Site}}},
		}
	case "um":
		// Partida que a detecção automática tirou não se desmarca: fica liberada, senão a detecção
		// a tiraria de novo. Sem detecção, só some a marca manual (Has ignora liberação).
		auto := mi != nil && len(mi.Auto) > 0
		var changed bool
		var err error
		switch {
		case auto:
			changed, err = b.Marks.Clear(id, who.Name, time.Now())
		case b.Marks.Has(id):
			changed, err = b.Marks.Unset(id)
		}
		if err != nil {
			b.Log.Error("não consegui tirar a marca de cheater", "err", err)
			return Out{Text: writeFailText(err, "desfazer")}
		}
		if !changed {
			return Out{Text: "Essa partida não estava marcada."}
		}
		b.Log.Info("marca de cheater removida", "partida", id, "por", who.Name, "automatica", auto)
		b.refresh()
		if auto {
			return Out{Text: "Liberada. A detecção automática não tira mais essa partida, ela voltou para as estatísticas e a nota foi recalculada."}
		}
		return Out{Text: "Desmarcada. A partida voltou para as estatísticas e a nota foi recalculada."}
	}
	return Out{}
}

// cheaterCmd é o /cheater: lista as partidas marcadas com botão para desmarcar.
// Com um id (/cheater <id>), abre a mesma confirmação do botão do site.
func (b *Bot) cheaterCmd(ctx context.Context, m *Message, arg string) {
	if m == nil || b.Marks == nil {
		return
	}
	if m.Chat.Type != "private" {
		b.send(ctx, m.Chat.ID, privateOnly, m.MessageID)
		return
	}
	v := b.currentView()
	if v == nil {
		b.send(ctx, m.Chat.ID, loadingText, m.MessageID)
		return
	}
	if b.markerFor(v, m.From) == nil {
		b.send(ctx, m.Chat.ID, refuseText, m.MessageID)
		return
	}
	if arg != "" {
		b.askCheater(ctx, m, arg)
		return
	}
	b.sendOut(ctx, m.Chat.ID, b.cheaterList(v), 0)
}

// cheaterList é a lista das partidas fora da conta por cheater, com botão para desmarcar.
func (b *Bot) cheaterList(v *stats.View) Out {
	// Entram as marcas manuais e as partidas que a detecção automática tirou. Liberação não entra.
	type fora struct {
		at   time.Time
		why  []string
		auto bool
	}
	// Partida só de quem está fora do ranking não entra na lista (soOsDeFora).
	list := map[string]*fora{}
	for id, mk := range b.Marks.Snapshot() {
		if !mk.Cleared && !soOsDeFora(v, v.Matches[id]) {
			list[id] = &fora{at: mk.At, why: []string{"marcada por " + esc(mk.By)}}
		}
	}
	for id, mi := range v.Matches {
		if len(mi.Auto) == 0 || soOsDeFora(v, mi) {
			continue
		}
		f := list[id]
		if f == nil {
			f = &fora{at: mi.At}
			list[id] = f
		}
		f.auto = true
		f.why = append(f.why, "detectada automaticamente: "+esc(mi.AutoText()))
	}
	if len(list) == 0 {
		return Out{Text: "Nenhuma partida fora da conta por cheater. Para marcar, use o botão \"Tinha cheater?\" na partida, no site."}
	}
	ids := make([]string, 0, len(list))
	for id := range list {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if !list[ids[i]].at.Equal(list[ids[j]].at) {
			return list[ids[i]].at.After(list[ids[j]].at)
		}
		return ids[i] < ids[j]
	})
	var sb strings.Builder
	var kb Keyboard
	fmt.Fprintf(&sb, "Partidas fora da conta por cheater (%d):\n", len(ids))
	for i, id := range ids {
		if i == listMax {
			fmt.Fprintf(&sb, "\n... e mais %d.", len(ids)-listMax)
			break
		}
		f := list[id]
		fmt.Fprintf(&sb, "\n%d. %s · %s", i+1, matchLine(v, id, v.Matches[id]), strings.Join(f.why, "; "))
		label := "Desmarcar"
		if f.auto {
			label = "Liberar"
		}
		kb = append(kb, []Button{{Text: fmt.Sprintf("%s %d", label, i+1), Data: "um:" + id}})
	}
	return Out{Text: sb.String(), KB: kb}
}

func (b *Bot) refresh() {
	if b.OnMarks != nil {
		b.OnMarks()
	}
}

func matchLine(v *stats.View, id string, mi *stats.MatchInfo) string {
	if mi == nil {
		return "Partida <code>" + esc(id) + "</code>"
	}
	return fmt.Sprintf("<b>%s</b>, %s, %d–%d (%s)", esc(web.MapName(mi.Map)), mi.At.In(brt).Format("02/01/2006 15:04"),
		mi.MyScore, mi.TheirScore, esc(web.DataSourceLabel(mi.DataSource)))
}

func namesOf(v *stats.View, mi *stats.MatchInfo) string {
	if mi == nil || v == nil {
		return "quem jogou"
	}
	var names []string
	for _, id := range mi.Players {
		if p := v.ByID[id]; p != nil && !p.Unranked {
			names = append(names, esc(p.Name))
		}
	}
	switch len(names) {
	case 0:
		return "quem jogou"
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " e " + names[len(names)-1]
}

// cheaterNoticeEnd é a frase do aviso de partida com cheater detectado.
const cheaterNoticeEnd = "Essa partida não valeu, bora de novo!"

// cheaterNotice é o aviso no grupo da partida com cheater: os nomes de todos que a detecção
// automática pegou, como vieram na partida, e a frase. A marca à mão não diz quem era, então sem
// detecção sai só a frase. Sem placar, mapa, destaques, motivo nem números. Liberar não depende
// dessa mensagem: é pelo link do site ou pelo /cheater no privado.
func cheaterNotice(mi *stats.MatchInfo) string {
	if len(mi.Auto) == 0 {
		return cheaterNoticeEnd
	}
	names := make([]string, 0, len(mi.Auto))
	for _, s := range mi.Auto {
		names = append(names, "<b>"+esc(s.Name)+"</b>")
	}
	label := "Cheater"
	if len(names) > 1 {
		label = "Cheaters"
	}
	return label + ": " + strings.Join(names, ", ") + "\n" + cheaterNoticeEnd
}

// cheatRule é a regra da detecção automática, para a ajuda.
func cheatRule() string {
	return fmt.Sprintf("A partida sai da conta sozinha quando alguém de fora da matilha tem Preaim até %s° ou Time to Damage até %s ms (em %d rounds ou mais), ou Aim %s ou mais na nota do perfil no Leetify. Não era cheater? /cheater no privado libera.",
		strconv.FormatFloat(stats.CheatPreaim, 'f', -1, 64), strconv.FormatFloat(stats.CheatTTD*1000, 'f', 0, 64),
		stats.CheatMinRounds, strconv.FormatFloat(stats.CheatAim, 'f', 0, 64))
}

// soOsDeFora diz que na partida só jogou quem está fora do ranking: ela não aparece nas listas.
func soOsDeFora(v *stats.View, mi *stats.MatchInfo) bool {
	if mi == nil || len(mi.Players) == 0 {
		return false
	}
	for _, id := range mi.Players {
		if p := v.ByID[id]; p == nil || !p.Unranked {
			return false
		}
	}
	return true
}

func writeFailText(err error, what string) string {
	if errors.Is(err, store.ErrMarksUnreadable) {
		return "O arquivo das marcas está ilegível e eu não gravo por cima para não perder o que tem lá. Avisa quem cuida do servidor."
	}
	return "Não consegui " + what + " agora. Tenta de novo daqui a pouco."
}
