package bot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

// Lances das partidas. O gravador lê a demo e manda o catálogo inteiro (clipper.Catalog); aqui a
// matilha escolhe a partida, filtra (3K+, clutch, especiais, vacilos) e pede o lance. O que já
// está gravado chega na hora; o resto entra na fila do gravador, e a mensagem do pedido vira uma
// barra de progresso que se atualiza sozinha até o vídeo chegar.
//
// Botões: L:l (partidas), L:m:<partida>:<filtro><página> (lances), L:p:<partida>:<n> (pedir) e
// L:o:<partida> (abrir os lances numa mensagem nova: é o botão embaixo do vídeo de um clipe, que
// não pode ser trocado pela lista).

const (
	lancesPerPage   = 8
	lancesMatches   = 8
	renderTick      = 4 * time.Second
	renderStaleness = 15 * time.Minute // sem notícia do gravador há mais que isso: desligado
)

type lanceFilter struct {
	code, label string
	ok          func(clipper.Moment) bool
}

func hasTag(tags ...string) func(clipper.Moment) bool {
	return func(m clipper.Moment) bool {
		for _, t := range m.Tags {
			if slices.Contains(tags, t) {
				return true
			}
		}
		return false
	}
}

var lanceFilters = []lanceFilter{
	{"a", "Todos", func(clipper.Moment) bool { return true }},
	{"k", "3K+", func(m clipper.Moment) bool { return m.Kills >= 3 }},
	{"c", "Clutch", hasTag("clutch")},
	{"e", "Especiais", hasTag("noscope", "wallbang", "smoke", "jump", "blind", "knife", "flick")},
	{"v", "Vacilos", clipper.Moment.Fail},
}

func filterOf(code string) lanceFilter {
	for _, f := range lanceFilters {
		if f.code == code {
			return f
		}
	}
	return lanceFilters[0]
}

func catalogLabel(c clipper.Catalog, v *stats.View) string { return web.CatalogLabel(c, v) }

func shortTitle(title, gameMap string) string { return web.ShortTitle(title, gameMap) }

func (b *Bot) lanceWho(steam string, v *stats.View) string {
	if v != nil {
		if p := v.ByID[steam]; p != nil {
			return p.Name
		}
	}
	return "alguém"
}

// lancesList é a lista das últimas partidas com lances.
func (b *Bot) lancesList(v *stats.View) Out {
	back := []Button{{Text: "Menu", Data: "c:menu"}}
	if b.Board == nil {
		return Out{Text: "O gravador da BNF não está ligado aqui.", KB: Keyboard{back}}
	}
	var kb Keyboard
	for _, c := range b.Board.Catalogs() {
		if len(c.Moments) == 0 {
			continue
		}
		kb = append(kb, []Button{{Text: catalogLabel(c, v), Data: "L:m:" + c.Match + ":a0"}})
		if len(kb) == lancesMatches {
			break
		}
	}
	if len(kb) == 0 {
		return Out{Text: "<b>Lances das partidas</b>\nAinda não tem partida aqui. Ela aparece depois que o gravador lê a demo, e isso só rola pra quem ligou os clipes automáticos (/configurar no privado).", KB: Keyboard{back}}
	}
	text := "<b>Lances das partidas</b>\nEscolhe a partida. Lance que já foi gravado chega na hora; o resto vai pra fila do gravador e eu aviso quando sair."
	return Out{Text: text, KB: append(kb, back)}
}

// lancesMatch são os lances de uma partida, com filtro e página.
func (b *Bot) lancesMatch(match, filter string, page int, v *stats.View) Out {
	back := []Button{{Text: "Partidas", Data: "L:l"}, {Text: "Menu", Data: "c:menu"}}
	if b.Board == nil {
		return Out{Text: "O gravador da BNF não está ligado aqui.", KB: Keyboard{back}}
	}
	c, ok := b.Board.Catalog(match)
	if !ok {
		return Out{Text: "Essa partida saiu da lista.", KB: Keyboard{back}}
	}
	f := filterOf(filter)
	type item struct {
		i int
		m clipper.Moment
	}
	var list []item
	count := map[string]int{}
	for i, m := range c.Moments {
		for _, x := range lanceFilters {
			if x.ok(m) {
				count[x.code]++
			}
		}
		if f.ok(m) {
			list = append(list, item{i, m})
		}
	}
	slices.SortStableFunc(list, func(a, b item) int { return cmp.Compare(b.m.Score, a.m.Score) })
	pages := max(1, (len(list)+lancesPerPage-1)/lancesPerPage)
	page = min(max(page, 0), pages-1)
	shown := list[page*lancesPerPage : min(len(list), (page+1)*lancesPerPage)]

	waiting := map[string]bool{}
	for _, r := range b.Board.Pending() {
		waiting[r.Key] = true
	}
	var sb strings.Builder
	sb.WriteString("<b>" + esc(catalogLabel(c, v)) + "</b>\n")
	var names []string
	for _, id := range c.Pack {
		names = append(names, esc(b.lanceWho(id, v)))
	}
	if len(names) > 0 {
		sb.WriteString("Da matilha: " + strings.Join(names, ", ") + "\n")
	}
	sb.WriteString("\n")
	if len(shown) == 0 {
		sb.WriteString("Nenhum lance nesse filtro.\n")
	}
	var nums []Button
	for n, it := range shown {
		mark := ""
		if b.Subs != nil {
			if _, ok := b.Subs.ByKey(it.m.Key); ok {
				mark = " ✅"
			}
		}
		if mark == "" && waiting[it.m.Key] {
			mark = " ⏳"
		}
		num := page*lancesPerPage + n + 1
		fmt.Fprintf(&sb, "%d. <b>%s</b> · %s · R%d%s\n", num, esc(b.lanceWho(it.m.Steam64, v)), esc(shortTitle(it.m.Title, c.Map)), it.m.Round, mark)
		nums = append(nums, Button{Text: strconv.Itoa(num), Data: "L:p:" + c.Match + ":" + strconv.Itoa(it.i)})
	}
	sb.WriteString("\nToca no número pra pedir. ✅ já gravado, ⏳ na fila.")

	var kb Keyboard
	for i := 0; i < len(nums); i += 4 {
		kb = append(kb, nums[i:min(i+4, len(nums))])
	}
	var filters []Button
	for _, x := range lanceFilters {
		if count[x.code] == 0 {
			continue
		}
		label := fmt.Sprintf("%s (%d)", x.label, count[x.code])
		if x.code == f.code {
			label = "• " + label
		}
		filters = append(filters, Button{Text: label, Data: "L:m:" + c.Match + ":" + x.code + "0"})
	}
	for i := 0; i < len(filters); i += 3 {
		kb = append(kb, filters[i:min(i+3, len(filters))])
	}
	if pages > 1 {
		var nav []Button
		if page > 0 {
			nav = append(nav, Button{Text: "◀", Data: fmt.Sprintf("L:m:%s:%s%d", c.Match, f.code, page-1)})
		}
		nav = append(nav, Button{Text: fmt.Sprintf("%d/%d", page+1, pages), Data: fmt.Sprintf("L:m:%s:%s%d", c.Match, f.code, page)})
		if page < pages-1 {
			nav = append(nav, Button{Text: "▶", Data: fmt.Sprintf("L:m:%s:%s%d", c.Match, f.code, page+1)})
		}
		kb = append(kb, nav)
	}
	return Out{Text: sb.String(), KB: append(kb, back)}
}

// lancesNav é a navegação (lista e lances), igual no Telegram e no Discord. ok=false se o dado
// não é de navegação.
func (b *Bot) lancesNav(arg string, v *stats.View) (Out, bool) {
	kind, rest, _ := strings.Cut(arg, ":")
	switch kind {
	case "l":
		return b.lancesList(v), true
	case "o": // no Discord, o botão do post do clipe abre só para quem clicou
		return b.lancesMatch(rest, "a", 0, v), true
	case "m":
		i := strings.LastIndex(rest, ":")
		if i < 0 || len(rest) < i+2 {
			return b.lancesList(v), true
		}
		match, fp := rest[:i], rest[i+1:]
		page, _ := strconv.Atoi(fp[1:])
		return b.lancesMatch(match, fp[:1], page, v), true
	}
	return Out{}, false
}

// pickArg lê L:p:<partida>:<n>.
func (b *Bot) pickArg(rest string) (clipper.Catalog, clipper.Moment, bool) {
	i := strings.LastIndex(rest, ":")
	if i < 0 || b.Board == nil {
		return clipper.Catalog{}, clipper.Moment{}, false
	}
	n, err := strconv.Atoi(rest[i+1:])
	c, ok := b.Board.Catalog(rest[:i])
	if err != nil || !ok || n < 0 || n >= len(c.Moments) {
		return clipper.Catalog{}, clipper.Moment{}, false
	}
	return c, c.Moments[n], true
}

// renderFor diz se a pessoa já pediu esse lance e ele ainda está na fila.
func (b *Bot) renderFor(key string, by int64) bool {
	for _, r := range b.Board.Renders() {
		if r.Key == key && r.By == by && r.State == clipper.RenderWait {
			return true
		}
	}
	return false
}

// addRender guarda o pedido; devolve o pedido ou o aviso para quem pediu.
func (b *Bot) addRender(c clipper.Catalog, m clipper.Moment, u *User, r clipper.Render) (clipper.Render, string) {
	if b.renderFor(m.Key, u.ID) {
		return clipper.Render{}, "Esse você já pediu, tá na fila."
	}
	r.Match, r.Key, r.By, r.ByName = c.Match, m.Key, u.ID, u.FirstName
	got, err := b.Board.AddRender(r, time.Now())
	switch {
	case errors.Is(err, clipper.ErrTooManyWait):
		return clipper.Render{}, fmt.Sprintf("Você já tem %d lances na fila. Espera sair algum.", clipper.MaxRenders)
	case err != nil:
		return clipper.Render{}, "Esse lance saiu da lista. Abre a partida de novo."
	}
	return got, ""
}

// lancesCallback é o clique nos botões L: do Telegram.
func (b *Bot) lancesCallback(ctx context.Context, q *CallbackQuery, arg string, v *stats.View) string {
	// Embaixo do vídeo: a lista vem numa mensagem nova, o vídeo fica.
	if rest, ok := strings.CutPrefix(arg, "o:"); ok {
		if b.Board == nil {
			return ""
		}
		if _, ok := b.Board.Catalog(rest); !ok {
			return "Essa partida saiu da lista."
		}
		b.sendOut(ctx, q.Message.Chat.ID, b.lancesMatch(rest, "a", 0, v), 0)
		return ""
	}
	if o, ok := b.lancesNav(arg, v); ok {
		b.replace(ctx, q.Message, o)
		return ""
	}
	kind, rest, _ := strings.Cut(arg, ":")
	if kind != "p" {
		return ""
	}
	c, m, ok := b.pickArg(rest)
	if !ok {
		return "Esse lance saiu da lista. Abre a partida de novo."
	}
	chat := q.Message.Chat.ID
	if clip, ok := b.readyClip(m.Key); ok {
		caption := b.renderCaption(clip, q.From.FirstName)
		go func() {
			if err := b.sendClipVideo(context.WithoutCancel(ctx), chat, clip, caption); err != nil {
				b.Log.Warn("lance pronto não foi", "err", err)
			}
		}()
		return "Esse já tava gravado, mandei aí."
	}
	r, warn := b.addRender(c, m, q.From, clipper.Render{Chat: chat, Thread: threadOf(ctx)})
	if warn != "" {
		return warn
	}
	st, _ := b.Board.Status()
	id, err := b.TG.SendMsg(ctx, chat, Out{Text: b.renderText(r, st, b.Board.Pending(), time.Now(), v)}, 0)
	if err == nil && id != 0 {
		b.Board.UpdateRender(r.ID, func(x *clipper.Render) { x.Msg = id })
	}
	return "Pedido feito. A barra vai andando na mensagem."
}

// clipKB é o botão embaixo do vídeo de um clipe do gravador: os outros lances da mesma partida,
// se o gravador mandou o catálogo dela.
func (b *Bot) clipKB(c subs.Clip) Keyboard {
	if b.Board == nil || c.Source != subs.SourceBNF {
		return nil
	}
	match, _, ok := strings.Cut(c.Key, ":")
	if !ok {
		return nil
	}
	cat, ok := b.Board.Catalog(match)
	if !ok || len(cat.Moments) < 2 {
		return nil
	}
	return Keyboard{{{Text: fmt.Sprintf("🎯 Outros %d lances dessa partida", len(cat.Moments)-1), Data: "L:o:" + match}}}
}

// curView é a última view, para quem roda fora de um comando.
func (b *Bot) curView() *stats.View {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.view
}

// readyClip é o clipe do lance, se já está no site.
func (b *Bot) readyClip(key string) (subs.Clip, bool) {
	if b.Subs == nil {
		return subs.Clip{}, false
	}
	c, ok := b.Subs.ByKey(key)
	return c, ok && c.Video()
}

func (b *Bot) renderCaption(c subs.Clip, by string) string {
	s := "🎬 <b>" + html.EscapeString(cmp.Or(c.Title, "Lance da matilha")) + "</b>\n" + html.EscapeString(b.clipWho(c))
	if by != "" {
		s += " · pedido por " + html.EscapeString(by)
	}
	return s + "\n<a href=\"" + b.clipLink(c) + "\">Ver no site</a>"
}

// bar desenha a barra de progresso em 10 pedaços.
func bar(pct float64) string {
	n := int(min(max(pct, 0), 100) / 10)
	return strings.Repeat("▰", n) + strings.Repeat("▱", 10-n) + fmt.Sprintf(" %d%%", int(pct))
}

// renderText é a mensagem do pedido: o lance, quem pediu e onde está (fila, etapa, barra).
func (b *Bot) renderText(r clipper.Render, st clipper.Status, pending []clipper.Render, now time.Time, v *stats.View) string {
	var sb strings.Builder
	sb.WriteString("🎬 <b>" + esc(r.Title) + "</b>\n")
	sb.WriteString(esc(b.lanceWho(r.Steam64, v)))
	if r.ByName != "" {
		sb.WriteString(" · pedido por " + esc(r.ByName))
	}
	sb.WriteString("\n\n")
	switch r.State {
	case clipper.RenderDone:
		sb.WriteString("✅ Pronto! O vídeo tá aqui embaixo.")
		return sb.String()
	case clipper.RenderFailed:
		sb.WriteString("❌ Não deu: " + esc(cmp.Or(r.Err, "a gravação falhou")) + ".")
		return sb.String()
	}
	pos, job, eta := st.RenderWait(pending, r.Key)
	switch {
	case st.At.IsZero() || now.Sub(st.At) > renderStaleness:
		sb.WriteString("O gravador tá desligado agora. O pedido fica guardado e sai quando ele voltar.\n")
		sb.WriteString(bar(0))
	case job != nil:
		fmt.Fprintf(&sb, "%s · %s\n%s", capFirst(clipper.CleanStage(job.Stage)), minutes(eta), bar(job.Pct))
	case st.Busy != "":
		fmt.Fprintf(&sb, "Na fila: %dº. A máquina do gravador tá em uso agora, começa quando liberar.\n%s", max(pos, 1), bar(0))
	default:
		fmt.Fprintf(&sb, "Na fila: %dº · %s\n%s", max(pos, 1), minutes(eta), bar(0))
	}
	return sb.String()
}

func capFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// watchRenders atualiza a barra de cada pedido esperando, a cada poucos segundos, só quando o
// texto muda.
func (b *Bot) watchRenders(ctx context.Context) {
	last := map[string]string{}
	for sleep(ctx, renderTick) {
		if b.Board == nil {
			return
		}
		st, _ := b.Board.Status()
		pending := b.Board.Pending()
		v := b.curView()
		now := time.Now()
		live := map[string]bool{}
		for _, r := range b.Board.Renders() {
			if r.State != clipper.RenderWait || (r.Msg == 0 && r.DCMsg == "") {
				continue
			}
			live[r.ID] = true
			text := b.renderText(r, st, pending, now, v)
			if last[r.ID] == text {
				continue
			}
			last[r.ID] = text
			b.showRender(ctx, r, text)
		}
		for id := range last {
			if !live[id] {
				delete(last, id)
			}
		}
	}
}

// showRender troca o texto da mensagem do pedido no Telegram e no Discord.
func (b *Bot) showRender(ctx context.Context, r clipper.Render, text string) {
	if r.Msg != 0 && b.TG != nil {
		if err := b.TG.Edit(ctx, r.Chat, r.Msg, Out{Text: text}); err != nil && !strings.Contains(err.Error(), "not modified") {
			b.Log.Warn("barra do lance não atualizou", "err", err)
		}
	}
	if r.DCMsg != "" {
		if dc := b.dcConn(); dc != nil {
			if err := dcEdit(ctx, dc.s, DiscordMsg{Channel: r.DCChannel, Msg: r.DCMsg}, b.discordMessage(Out{Text: text})); err != nil {
				b.Log.Warn("discord: barra do lance não atualizou", "err", err)
			}
		}
	}
}

// RenderDone entrega o lance pedido para cada um que pediu (uma vez por chat) e fecha a barra.
func (b *Bot) RenderDone(done []clipper.Render, c subs.Clip) {
	ctx := context.Background()
	st, _ := b.Board.Status()
	v := b.curView()
	sentTG, sentDC := map[int64]bool{}, map[string]bool{}
	for _, r := range done {
		b.showRender(ctx, r, b.renderText(r, st, nil, time.Now(), v))
		if r.State != clipper.RenderDone || !c.Video() {
			continue
		}
		if r.Chat != 0 && b.TG != nil && !sentTG[r.Chat] {
			sentTG[r.Chat] = true
			if err := b.sendClipVideo(WithThread(ctx, r.Thread), r.Chat, c, b.renderCaption(c, r.ByName)); err != nil {
				b.Log.Warn("lance pedido não chegou", "chat", r.Chat, "err", err)
			}
		}
		if r.DCChannel != "" && !sentDC[r.DCChannel] {
			sentDC[r.DCChannel] = true
			b.discordSendTo(ctx, r.DCChannel, b.discordClipMessage(c), b.Site+c.Path())
		}
	}
}

// dcLancePick é o pedido de lance pelo Discord: o vídeo pronto, ou a barra, saem no canal para
// todo mundo ver; a resposta para quem clicou fica só com ele.
func (b *Bot) dcLancePick(ctx context.Context, channel, rest string, u *User, v *stats.View) Out {
	c, m, ok := b.pickArg(rest)
	if !ok {
		return Out{Text: "Esse lance saiu da lista. Abre a partida de novo."}
	}
	if clip, ok := b.readyClip(m.Key); ok {
		go b.discordSendTo(context.WithoutCancel(ctx), channel, b.discordClipMessage(clip), b.Site+clip.Path())
		return Out{Text: "Esse já tava gravado, mandei no canal."}
	}
	r, warn := b.addRender(c, m, u, clipper.Render{DCChannel: channel})
	if warn != "" {
		return Out{Text: warn}
	}
	if dc := b.dcConn(); dc != nil {
		st, _ := b.Board.Status()
		msg := b.discordMessage(Out{Text: b.renderText(r, st, b.Board.Pending(), time.Now(), v)})
		if sent, err := dc.s.ChannelMessageSendComplex(channel, msg, discordgo.WithContext(ctx)); err == nil {
			b.Board.UpdateRender(r.ID, func(x *clipper.Render) { x.DCMsg = sent.ID })
		}
	}
	return Out{Text: "Pedido feito. A barra tá no canal e o vídeo sai lá quando ficar pronto."}
}
