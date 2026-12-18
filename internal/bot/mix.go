package bot

import (
	"context"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Zuzawerewolf/BNF/internal/card"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

// guestRating é a nota de quem não tem Nota do Grupo, usada só no sorteio.
const guestRating = 50.0

// rating é a Nota do Grupo de alguém da matilha, ou a mediana da matilha para quem é de fora.
// Quem está fora do ranking entra com a própria nota (calculada à parte) e não conta na mediana.
func rating(v *stats.View, steam string) float64 {
	if v == nil {
		return guestRating
	}
	if p := v.ByID[steam]; p != nil {
		if s := p.ScoreValue(); s != nil {
			return *s
		}
	}
	var all []float64
	for _, p := range v.Players {
		if s := p.ScoreValue(); s != nil && !p.Unranked {
			all = append(all, *s)
		}
	}
	if len(all) == 0 {
		return guestRating
	}
	slices.Sort(all)
	return all[len(all)/2]
}

// mixPlayer monta quem clicou: com nick do site se o Telegram está ligado, senão com o nome do Telegram.
func (b *Bot) mixPlayer(u *User, v *stats.View) mix.Player {
	steam := b.linkedSteam(u, v)
	if steam == "" {
		steam = steamByName(u, v)
	}
	name := u.FirstName
	if steam != "" && v != nil && v.ByID[steam] != nil {
		name = v.ByID[steam].Name
	} else {
		steam = ""
		if name == "" {
			name = userName(u)
		}
	}
	return mix.Player{Name: name, Steam: steam, TG: u.ID, Rating: b.mixRating(v, steam, name)}
}

// steamByName acha a pessoa da matilha cujo nome é a primeira palavra do nome do
// Telegram ou o @, quando só uma bate. Vale só para o mix: marcar cheater e mandar
// clipe continuam pedindo o /eusou.
func steamByName(u *User, v *stats.View) string {
	if v == nil {
		return ""
	}
	var keys []string
	if f := strings.Fields(u.FirstName); len(f) > 0 {
		keys = append(keys, f[0])
	}
	if u.Username != "" {
		keys = append(keys, u.Username)
	}
	found := ""
	for _, p := range v.Players {
		for _, k := range keys {
			if strings.EqualFold(p.Name, k) {
				if found != "" && found != p.ID {
					return ""
				}
				found = p.ID
			}
		}
	}
	return found
}

// mixRating é a nota usada no sorteio: Nota do Grupo mais o Elo de mix (100 de Elo
// valem 12 pontos de nota). Quem nunca jogou mix fica só com a nota.
func (b *Bot) mixRating(v *stats.View, steam, name string) float64 {
	r := rating(v, steam)
	if b.Mixes == nil {
		return r
	}
	key := steam
	if key == "" {
		key = "nome:" + name
	}
	if e, ok := mix.Elo(b.Mixes.List())[key]; ok {
		r += (e - 1000) * 0.12
	}
	return r
}

// playingNow diz se a pessoa está com o CS2 aberto, pela Steam.
func (b *Bot) playingNow(p mix.Player) bool {
	if p.Steam == "" {
		return false
	}
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	return v != nil && v.ByID[p.Steam] != nil && v.ByID[p.Steam].Playing
}

func mixHead(m mix.Mix) string {
	parts := []string{"<b>MIX</b>"}
	if m.Title != "" {
		parts = append(parts, esc(m.Title))
	}
	if m.Map != "" {
		parts = append(parts, esc(web.MapName(m.Map)))
	}
	parts = append(parts, fmt.Sprintf("%dx%d", m.Size, m.Size))
	if !m.At.IsZero() {
		parts = append(parts, m.At.In(brt).Format("15:04"))
	}
	return strings.Join(parts, " · ")
}

func playerLabel(p mix.Player) string {
	if p.Guest() {
		return esc(p.Name) + " <i>(convidado)</i>"
	}
	return esc(p.Name)
}

func teamName(m mix.Mix, i int) string {
	if i < 0 || i >= len(m.Teams) {
		return "a definir"
	}
	return m.Teams[i].Name
}

func gameLine(m mix.Mix, i int) string {
	g := m.Games[i]
	a, b := teamName(m, g.A), teamName(m, g.B)
	if g.A < 0 && g.FromA >= 0 {
		a = "quem ganhar " + strings.ToLower(m.GameLabel(g.FromA))
	}
	if g.B < 0 && g.FromB >= 0 {
		b = "quem ganhar " + strings.ToLower(m.GameLabel(g.FromB))
	}
	switch {
	case g.Played() && g.Scored():
		return fmt.Sprintf("%s: %s <b>%d × %d</b> %s", m.GameLabel(i), a, g.ScoreA, g.ScoreB, b)
	case g.Played():
		w := a
		if g.Winner == g.B {
			w = b
		}
		return fmt.Sprintf("%s: %s × %s, venceu %s", m.GameLabel(i), a, b, w)
	case g.Ready():
		return fmt.Sprintf("%s: %s × %s (agora)", m.GameLabel(i), a, b)
	}
	return fmt.Sprintf("%s: %s × %s", m.GameLabel(i), a, b)
}

// mixCard é a mensagem do mix no grupo, com cara de lobby: cabeçalho, placar, os
// dois lados com as vagas numeradas, reserva e veto. A mesma mensagem muda a cada clique.
func (b *Bot) mixCard(m mix.Mix, clips int) Out {
	var sb strings.Builder
	sb.WriteString(mixHead(m))
	id := m.ID
	site := Button{Text: "No site", URL: b.Site + "/mix/" + id}
	switch m.State {
	case mix.StateCanceled:
		sb.WriteString("\n\nCancelado.")
		return Out{Text: sb.String()}

	case mix.StateOpen:
		sb.WriteString("\n<b>Lista aberta</b>")
		if m.ByName != "" {
			fmt.Fprintf(&sb, " · marcado por %s", esc(m.ByName))
		}
		k, per := mix.Shape(len(m.Players), m.Size)
		fmt.Fprintf(&sb, "\n\n<b>Lobby</b> · %d/%d\n", min(len(m.Players), 2*m.Size), 2*m.Size)
		sb.WriteString(openTable(m))
		if extra := m.Players[min(len(m.Players), 2*m.Size):]; len(extra) > 0 {
			label := "Reserva"
			if k > 2 {
				label = "Fila (vira mais times)"
			}
			fmt.Fprintf(&sb, "<b>%s:</b> %s\n", label, names(extra, true))
		}
		var inCS []string
		for _, p := range m.Players {
			if b.playingNow(p) {
				inCS = append(inCS, esc(p.Name))
			}
		}
		if len(inCS) > 0 {
			fmt.Fprintf(&sb, "No CS2 agora: %s\n", strings.Join(inCS, ", "))
		}
		sb.WriteString("\n")
		switch n := m.Need(); {
		case len(m.Players) == 0:
			sb.WriteString("Ninguém ainda. Toca em Tô dentro pra entrar.")
		case n > 0 && len(m.Players) >= 4:
			fmt.Fprintf(&sb, "Faltam %d pro %dx%d. Se fechar agora, vira %dx%d.", n, m.Size, m.Size, per, per)
		case n > 0:
			fmt.Fprintf(&sb, "Faltam %d pro %dx%d.", n, m.Size, m.Size)
		case k > 2:
			fmt.Fprintf(&sb, "Dá pra %d times. Se sortear agora, vira mini torneio.", k)
		default:
			sb.WriteString("Lista fechada. Quem entrar agora fica na reserva.")
		}
		// Com veto (dois times, fora do 2x2) não tem votação: o mapa sai dos capitães.
		votes := m.Map == "" && !m.AutoVeto(k)
		switch {
		case m.Map != "":
		case votes:
			if line := voteLine(m); line != "" {
				sb.WriteString("\n" + line)
			}
		default:
			sb.WriteString("\nMapa: os capitães vetam depois do sorteio.")
		}
		kb := Keyboard{
			{{Text: "Tô dentro", Data: "m:" + id + ":in"}, {Text: "Sair", Data: "m:" + id + ":out"}},
		}
		if votes {
			kb = append(kb, b.voteKB(m)...)
		}
		if len(m.Players) >= 2 {
			kb = append(kb, []Button{{Text: "Sortear times", Data: "m:" + id + ":go"}, {Text: "Equilibrar times", Data: "m:" + id + ":eq"}},
				[]Button{{Text: "Capitães escolhem", Data: "m:" + id + ":draft"}, hourButton(id)})
		} else {
			kb = append(kb, []Button{hourButton(id)})
		}
		kb = append(kb, []Button{site, {Text: "Cancelar", Data: "m:" + id + ":x"}})
		return Out{Text: sb.String(), KB: kb}
	}

	if m.State == mix.StateDraft && m.Draft != nil {
		return b.draftCard(m)
	}
	champ := m.Champion()
	switch {
	case champ >= 0:
		fmt.Fprintf(&sb, "\n<b>Encerrado · %s campeão!</b>", teamName(m, champ))
	case m.Vetoing():
		sb.WriteString("\n<b>Times prontos · veto de mapas</b>")
	default:
		sb.WriteString("\n<b>Em jogo</b>")
	}
	sb.WriteString("\n\n")
	if len(m.Teams) == 2 && len(m.Games) == 1 {
		sb.WriteString(scoreLine(m) + "\n")
	}
	sb.WriteString(teamsTable(m, nil))
	if line, note := web.EvenLine(m, b.currentView()); line != "" {
		sb.WriteString(esc(line) + "\n")
		if note != "" {
			sb.WriteString("<i>" + esc(note) + "</i>\n")
		}
	}
	if len(m.Bench) > 0 {
		fmt.Fprintf(&sb, "<b>Reserva:</b> %s\n", names(m.Bench, true))
	}
	if v := vetoText(m); v != "" {
		sb.WriteString("\n" + v + "\n")
	}
	if len(m.Games) > 1 {
		sb.WriteString("\n<b>Jogos</b>\n")
		for i := range m.Games {
			sb.WriteString(gameLine(m, i) + "\n")
		}
	}
	if clips > 0 {
		word := "clipes"
		if clips == 1 {
			word = "clipe"
		}
		fmt.Fprintf(&sb, "\n%d %s do mix no site.", clips, word)
	}

	var kb Keyboard
	if m.Vetoing() {
		kb = append(kb, vetoKB(m)...)
	} else if next := m.Next(); next >= 0 {
		g := m.Games[next]
		sb.WriteString("\nPra anotar o placar: <code>/placar 13 9</code>, na ordem do jogo. Se a partida aparecer no Leetify, eu anoto sozinho.")
		kb = append(kb, []Button{
			{Text: "" + m.Teams[g.A].Name + " ganhou", Data: fmt.Sprintf("m:%s:w:%d:0", id, next)},
			{Text: "" + m.Teams[g.B].Name + " ganhou", Data: fmt.Sprintf("m:%s:w:%d:1", id, next)},
		})
	}
	played := slices.ContainsFunc(m.Games, mix.Game.Played)
	if !played {
		row := []Button{{Text: "Voltar pra lista", Data: "m:" + id + ":open"}}
		if m.CanVeto() {
			row = append(row, Button{Text: "Vetar mapas", Data: "m:" + id + ":veto"})
		}
		kb = append(kb, []Button{{Text: "Sortear de novo", Data: "m:" + id + ":go"}, {Text: "Equilibrar times", Data: "m:" + id + ":eq"}}, row)
	} else {
		kb = append(kb, []Button{{Text: "Desfazer placar", Data: "m:" + id + ":undo"}})
	}
	if champ >= 0 {
		if name, n := m.MVP(); n > 0 {
			fmt.Fprintf(&sb, "\nMVP até agora: <b>%s</b>, %d %s.", esc(name), n, map[bool]string{true: "voto", false: "votos"}[n == 1])
		} else {
			sb.WriteString("\nVota no MVP do mix nos botões.")
		}
		var row []Button
		for t, team := range m.Teams {
			for i, p := range team.Players {
				row = append(row, Button{Text: p.Name, Data: fmt.Sprintf("m:%s:mvp:%d:%d", id, t, i)})
				if len(row) == 3 {
					kb = append(kb, row)
					row = nil
				}
			}
		}
		if len(row) > 0 {
			kb = append(kb, row)
		}
	}
	row := []Button{site}
	if champ >= 0 {
		row = append(row, Button{Text: "Revanche", Data: "m:" + id + ":rematch"})
	}
	if champ >= 0 && b.Subs != nil {
		row = append(row, Button{Text: "Mandar clipe", URL: b.deepLink("enviar")})
	}
	kb = append(kb, row)
	return Out{Text: sb.String(), KB: kb}
}

// names junta os nomes escapados; guest marca quem é convidado.
func names(ps []mix.Player, guest bool) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		if guest {
			out[i] = playerLabel(p)
		} else {
			out[i] = esc(p.Name)
		}
	}
	return strings.Join(out, ", ")
}

// scoreLine é o placar do jogo de dois times: "🔵 Azul 13 × 9 Vermelho 🔴", ou a nota média antes do jogo.
func scoreLine(m mix.Mix) string {
	g := m.Games[0]
	a, bb := m.Teams[0], m.Teams[1]
	switch {
	case g.Played() && g.Scored():
		return fmt.Sprintf("%s <b>%s %d × %d %s</b> %s", mix.Icon(0), a.Name, g.ScoreA, g.ScoreB, bb.Name, mix.Icon(1))
	case g.Played():
		return fmt.Sprintf("%s <b>%s × %s</b> %s · venceu %s", mix.Icon(0), a.Name, bb.Name, mix.Icon(1), teamName(m, g.Winner))
	}
	return fmt.Sprintf("%s <b>%s</b> %.0f × %.0f <b>%s</b> %s <i>(nota média)</i>", mix.Icon(0), a.Name, a.Rating(), bb.Rating(), bb.Name, mix.Icon(1))
}

// Lobby em texto: duas colunas de largura fixa num <pre>, que o Telegram mostra em fonte monoespaçada.
const lobbyCol = 17

// plain tira do nome o que quebra o alinhamento no <pre> (emoji, símbolos) e corta na largura.
func plain(name string, width int) string {
	var sb strings.Builder
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
			sb.WriteRune(r)
		case unicode.IsSpace(r):
			sb.WriteRune(' ')
		case r < 0x7f && unicode.IsPrint(r):
			sb.WriteRune(r)
		}
	}
	s := strings.Join(strings.Fields(sb.String()), " ")
	if s == "" {
		s = "?"
	}
	if cols(s) <= width {
		return s
	}
	out := []rune{}
	w := 0
	for _, r := range s {
		if w+cols(string(r)) > width-1 {
			break
		}
		out = append(out, r)
		w += cols(string(r))
	}
	return strings.TrimSpace(string(out)) + "…"
}

// cols é a largura do texto em colunas: letras de CJK ocupam duas.
func cols(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case unicode.IsMark(r):
		case unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana):
			n += 2
		default:
			n++
		}
	}
	return n
}

// slot é uma vaga do lobby: "1 Zuza (c)" ou "3 —".
func slot(n int, p *mix.Player, captain bool) string {
	if p == nil {
		return fmt.Sprintf("%2d —", n)
	}
	w := lobbyCol - 3
	suffix := ""
	if captain {
		suffix = " (c)"
		w -= len(suffix)
	}
	return fmt.Sprintf("%2d %s%s", n, plain(p.Name, w), suffix)
}

// pair escreve as duas colunas lado a lado, já escapadas para o <pre>.
func pair(left, right []string) string {
	var sb strings.Builder
	for i := range max(len(left), len(right)) {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		pad := max(1, lobbyCol+1-cols(l))
		sb.WriteString(strings.TrimRight(l+strings.Repeat(" ", pad)+r, " ") + "\n")
	}
	return esc(strings.TrimSuffix(sb.String(), "\n"))
}

// openTable é o lobby antes do sorteio: quem chega ocupa as vagas alternando os lados.
func openTable(m mix.Mix) string {
	var left, right []string
	left, right = []string{"LADO A"}, []string{"LADO B"}
	for i := range 2 * m.Size {
		var p *mix.Player
		if i < len(m.Players) {
			p = &m.Players[i]
		}
		if i%2 == 0 {
			left = append(left, slot(i+1, p, false))
		} else {
			right = append(right, slot(i+1, p, false))
		}
	}
	return "<pre>" + pair(left, right) + "</pre>\n"
}

// teamsTable são os times, dois por bloco, com o capitão marcado e as vagas que faltam
// (no draft, per diz quantos cada time vai ter).
func teamsTable(m mix.Mix, per []int) string {
	col := func(t int) []string {
		if t >= len(m.Teams) {
			return nil
		}
		tm := m.Teams[t]
		out := []string{strings.ToUpper(plain(tm.Name, lobbyCol))}
		n := len(tm.Players)
		if t < len(per) {
			n = max(n, per[t])
		}
		for i := range n {
			var p *mix.Player
			if i < len(tm.Players) {
				p = &tm.Players[i]
			}
			out = append(out, slot(i+1, p, i == 0 && p != nil))
		}
		return out
	}
	var sb strings.Builder
	for t := 0; t < len(m.Teams); t += 2 {
		sb.WriteString("<pre>" + pair(col(t), col(t+1)) + "</pre>\n")
	}
	return sb.String()
}

// vetoText resume o veto: de quem é a vez, os banidos riscados e o que sobra, ou o mapa final.
func vetoText(m mix.Mix) string {
	v := m.Veto
	if v == nil {
		return ""
	}
	var sb strings.Builder
	total := len(v.Pool) - 1
	switch {
	case v.Done():
		fmt.Fprintf(&sb, "<b>Mapa: %s</b>, o que sobrou do veto.", esc(web.MapName(m.Map)))
	case v.Cut:
		sb.WriteString("<b>Veto interrompido</b>: o placar chegou antes do fim.")
	default:
		t := v.Turn()
		fmt.Fprintf(&sb, "<b>Veto de mapas</b> · %d de %d bans\n", len(v.Bans), total)
		if m.Vetoing() {
			fmt.Fprintf(&sb, "Vez do %s <b>%s</b>: o capitão %s toca no mapa pra banir.", mix.Icon(t), teamName(m, t), esc(m.Teams[t].Players[0].Name))
		} else {
			sb.WriteString("Veto parado.")
		}
	}
	if len(v.Bans) > 0 {
		parts := make([]string, len(v.Bans))
		for i, bn := range v.Bans {
			parts[i] = fmt.Sprintf("<s>%s</s> %s", esc(web.MapName(bn.Map)), mix.Icon(bn.Team))
		}
		sb.WriteString("\nBanidos: " + strings.Join(parts, ", "))
	}
	if m.Vetoing() {
		left := v.Left()
		for i, mp := range left {
			left[i] = esc(web.MapName(mp))
		}
		sb.WriteString("\nSobram: " + strings.Join(left, ", "))
	}
	return sb.String()
}

// vetoKB é um botão por mapa que sobra. O número do ban vai junto para um clique
// atrasado (de um cartão velho ou dois toques seguidos) não banir na vez seguinte.
func vetoKB(m mix.Mix) Keyboard {
	var kb Keyboard
	var row []Button
	n := len(m.Veto.Bans)
	for _, mp := range m.Veto.Left() {
		row = append(row, Button{Text: web.MapName(mp), Data: fmt.Sprintf("m:%s:b:%d:%s", m.ID, n, mp)})
		if len(row) == 4 {
			kb = append(kb, row)
			row = nil
		}
	}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	return kb
}

func (b *Bot) mixClips(id string) int {
	if b.Subs == nil {
		return 0
	}
	n := 0
	for _, c := range b.Subs.List() {
		if c.MixID == id {
			n++
		}
	}
	return n
}

func (b *Bot) changedMix() {
	if b.OnMix != nil {
		b.OnMix()
	}
}

// postMix manda o cartão do mix como mensagem nova, apaga a anterior e guarda o id.
func (b *Bot) postMix(ctx context.Context, m mix.Mix, reply int64) {
	b.mixPhotos(m)
	defer func() {
		if cur, ok := b.Mixes.Get(m.ID); ok {
			m = cur
		}
		b.discordMix(ctx, m)
	}()
	id, err := b.TG.SendMsg(ctx, m.Chat, b.mixCard(m, b.mixClips(m.ID)), reply)
	if err != nil {
		b.Log.Warn("não consegui mandar o mix", "err", err)
		return
	}
	old := m.Msg
	if _, err := b.Mixes.Update(m.ID, func(x *mix.Mix) error { x.Msg = id; return nil }); err != nil {
		b.Log.Warn("não consegui guardar a mensagem do mix", "err", err)
		if errors.Is(err, mix.ErrNotFound) {
			// O lobby venceu enquanto o cartão subia: o cartão novo, com botões, não fica.
			b.TG.Delete(ctx, m.Chat, id)
			return
		}
	}
	if old != 0 && old != id {
		b.TG.Delete(ctx, m.Chat, old)
	}
}

// editMix atualiza o cartão no lugar.
func (b *Bot) editMix(ctx context.Context, m mix.Mix) {
	b.mixPhotos(m)
	b.mixMu.Lock()
	defer b.mixMu.Unlock()
	b.editMixLocked(ctx, m)
}

// editMixLocked é o editMix com b.mixMu já travado. Se o lobby venceu entre o clique e aqui,
// o cartão fica com o aviso de "Mix expirado".
func (b *Bot) editMixLocked(ctx context.Context, m mix.Mix) {
	if !b.mixAlive(m.ID) {
		return
	}
	b.discordMix(ctx, m)
	if m.Msg == 0 {
		return
	}
	if err := b.TG.Edit(ctx, m.Chat, m.Msg, b.mixCard(m, b.mixClips(m.ID))); err != nil {
		b.Log.Info("não deu para editar o mix", "err", err)
	}
}

// mixAlive diz se o mix ainda está guardado (não venceu nem saiu).
func (b *Bot) mixAlive(id string) bool {
	_, ok := b.Mixes.Get(id)
	return ok
}

func mixHelp() string {
	return "<b>Mix</b>\n" +
		"Marque com <code>/mix hoje 22h mirage</code>. Cada um entra pelo botão Tô dentro.\n" +
		"Os times saem no Sortear times, no Equilibrar times (a menor diferença de Nota possível, sem sorte; no 4x5, a menor que a busca acha) ou no Capitães escolhem. Sem mapa marcado, os capitães banem um mapa cada, alternando, até sobrar um.\n" +
		"Pra achar a hora que junta mais gente: <code>/mix horario</code> ou o botão Sugerir horário.\n" +
		"O placar vai com <code>/placar 13 9</code> ou no botão do time.\n" +
		"No fim, tem voto de MVP e Revanche.\n" +
		expireRule()
}

// hoursText escreve uma duração redonda em horas: "6 horas".
func hoursText(d time.Duration) string {
	n := int(d.Hours())
	return fmt.Sprintf("%d %s", n, plural(n, "hora", "horas"))
}

// expireRule é a regra do lobby vencido, para as ajudas.
func expireRule() string {
	return fmt.Sprintf("Lobby sem placar some sozinho %s depois do horário marcado (ou %s depois de aberto, se não tem horário; com times sorteados, nunca antes de %s depois do sorteio), e o cartão avisa que expirou.",
		hoursText(mix.LateGrace), hoursText(mix.StaleAfter), hoursText(mix.ClipWindow))
}

// sendMixGuide manda o passo a passo do mix em imagem; se a imagem falhar, vai o texto.
func (b *Bot) sendMixGuide(ctx context.Context, chat int64, g card.Guide, caption string, reply int64, kb Keyboard) {
	png, err := card.RenderGuide(g)
	if err == nil {
		if err = b.TG.SendPhotoFile(ctx, chat, png, caption, kb); err == nil {
			return
		}
	}
	b.Log.Warn("guia do mix não foi em imagem", "err", err)
	b.sendOut(ctx, chat, Out{Text: caption + "\n\n" + mixHelp(), KB: kb}, reply)
}

// cmdMix trata /mix, /mix texto, /mix add nome e /mix tira nome.
func (b *Bot) cmdMix(ctx context.Context, m *Message, arg string, v *stats.View) {
	if b.Mixes == nil || m.From == nil {
		return
	}
	now := time.Now().UTC()
	help := Keyboard{{hourButton("-")}}
	if word, _, _ := strings.Cut(arg, " "); isHourWord(word) {
		if _, recent := b.sendHours(ctx, m.Chat.ID, m.MessageID, v, now, m.Chat.Type != "private"); recent {
			b.send(ctx, m.Chat.ID, "Mandei os horários há pouco, olha logo acima.", m.MessageID)
		}
		return
	}
	if m.Chat.Type == "private" {
		b.sendMixGuide(ctx, m.Chat.ID, mixGuide(b.Site), "O mix é marcado no grupo, para que todos vejam a lista.", m.MessageID, help)
		return
	}
	cur, active := b.Mixes.Active(m.Chat.ID, now)
	word, rest, _ := strings.Cut(arg, " ")
	switch strings.ToLower(word) {
	case "ajuda", "help", "?":
		b.sendMixGuide(ctx, m.Chat.ID, mixGuide(b.Site), "<b>Como marcar um mix</b>", m.MessageID, help)
		return
	case "add", "+", "bota", "põe", "poe", "tira", "-":
		if !active {
			b.send(ctx, m.Chat.ID, "Não tem mix aberto aqui. Marca um com <code>/mix hoje 22h</code>.", m.MessageID)
			return
		}
		removing := word == "tira" || word == "-"
		var names []string
		for _, n := range strings.Split(rest, ",") {
			if n = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(n), "@")); n != "" {
				names = append(names, n)
			}
		}
		if len(names) == 0 {
			b.send(ctx, m.Chat.ID, "Manda o nome junto: <code>/mix add Fulano, Ciclano</code>.", m.MessageID)
			return
		}
		updated, err := b.Mixes.Update(cur.ID, func(x *mix.Mix) error {
			for _, n := range names {
				var err error
				if removing {
					err = x.Leave(0, n)
				} else {
					p := mix.Player{Name: n, Rating: rating(v, "")}
					if v != nil {
						if fp := v.FindPlayer(n); fp != nil {
							p = mix.Player{Name: fp.Name, Steam: fp.ID, Rating: rating(v, fp.ID)}
						}
					}
					err = x.Join(p)
				}
				if err != nil && !errors.Is(err, mix.ErrIn) && !errors.Is(err, mix.ErrNotIn) {
					return err
				}
			}
			return nil
		})
		if err != nil {
			b.send(ctx, m.Chat.ID, mixErr(err), m.MessageID)
			return
		}
		b.changedMix()
		b.postMix(ctx, updated, 0)
		return
	}
	if active {
		if arg != "" {
			b.send(ctx, m.Chat.ID, "Já tem um mix valendo aqui. Cancela no botão Cancelar se quiser marcar outro.", m.MessageID)
		}
		b.postMix(ctx, cur, 0)
		return
	}
	nm := mix.New(arg, now)
	nm.Chat, nm.By, nm.ByName = m.Chat.ID, m.From.ID, userName(m.From)
	nm.Join(b.mixPlayer(m.From, v))
	if err := b.Mixes.Add(nm); err != nil {
		b.Log.Warn("não consegui criar o mix", "err", err)
		b.send(ctx, m.Chat.ID, "Não consegui marcar o mix agora. Tenta de novo daqui a pouco.", m.MessageID)
		return
	}
	b.changedMix()
	b.postMix(ctx, nm, 0)
}

// cmdPlacar trata "/placar 13 9" ou "/placar azul" no próximo jogo do mix aberto.
func (b *Bot) cmdPlacar(ctx context.Context, m *Message, arg string) {
	if b.Mixes == nil {
		return
	}
	if text := b.placar(ctx, m.Chat.ID, arg); text != "" {
		b.send(ctx, m.Chat.ID, text, m.MessageID)
	}
}

// placar põe o resultado no mix aberto do chat e posta o cartão. Devolve o recado de erro, ou
// vazio quando deu certo.
func (b *Bot) placar(ctx context.Context, chat int64, arg string) string {
	cur, ok := b.Mixes.Active(chat, time.Now().UTC())
	if !ok || cur.State != mix.StateClosed || cur.Next() < 0 {
		return "Não tem jogo esperando placar aqui."
	}
	gi := cur.Next()
	g := cur.Games[gi]
	side, sa, sb := -1, 0, 0
	f := strings.Fields(strings.NewReplacer("x", " ", "X", " ", "×", " ", "-", " ", "a", " ").Replace(arg))
	if len(f) == 2 {
		x, e1 := strconv.Atoi(f[0])
		y, e2 := strconv.Atoi(f[1])
		if e1 == nil && e2 == nil && x != y && x >= 0 && y >= 0 && x <= 40 && y <= 40 {
			sa, sb = x, y
			side = 0
			if y > x {
				side = 1
			}
		}
	} else if len(f) == 1 {
		for i, t := range []int{g.A, g.B} {
			if strings.EqualFold(f[0], cur.Teams[t].Name) {
				side = i
			}
		}
	}
	if side < 0 {
		return fmt.Sprintf("Não entendi. Manda <code>/placar 13 9</code> na ordem %s × %s, ou só o nome do time que ganhou.", esc(cur.Teams[g.A].Name), esc(cur.Teams[g.B].Name))
	}
	updated, err := b.Mixes.Update(cur.ID, func(x *mix.Mix) error {
		return x.Result(gi, side, sa, sb, "", false, time.Now().UTC())
	})
	if err != nil {
		return mixErr(err)
	}
	b.changedMix()
	b.postMix(ctx, updated, 0)
	return ""
}

var (
	// errOnlyOpener é quando alguém além de quem marcou (ou de um admin) pede o veto
	// ou mexe nos times depois do sorteio.
	errOnlyOpener = errors.New("só quem marcou o mix ou um admin faz isso")
	// errVoteVeto é voto de mapa num mix em que o mapa sai do veto.
	errVoteVeto = errors.New("com dois times o mapa sai do veto")
)

func mixErr(err error) string {
	switch {
	case errors.Is(err, mix.ErrNotTurn):
		if _, after, ok := strings.Cut(err.Error(), ": "); ok {
			return "Calma, " + after + "."
		}
		return "Calma, não é a vez do seu time."
	case errors.Is(err, mix.ErrNotCaptain):
		return "Só o capitão da vez mexe aqui."
	case errors.Is(err, mix.ErrMap):
		return "Esse mapa já saiu do veto."
	case errors.Is(err, errOnlyOpener):
		return "Só quem marcou o mix ou um admin faz isso."
	case errors.Is(err, mix.ErrEven):
		return "Os times já estão equilibrados."
	case errors.Is(err, errVoteVeto):
		return "Com dois times o mapa sai do veto dos capitães."
	case errors.Is(err, mix.ErrFull):
		return fmt.Sprintf("A lista já tem %d pessoas.", mix.MaxPlayers)
	case errors.Is(err, mix.ErrIn):
		return "Você já está na lista."
	case errors.Is(err, mix.ErrNotIn):
		return "Você não está na lista."
	case errors.Is(err, mix.ErrFew):
		return "Precisa de pelo menos 2 pessoas pra sortear."
	case errors.Is(err, mix.ErrState):
		return "Esse passo do mix já passou."
	case errors.Is(err, mix.ErrNotFound):
		return "Esse mix expirou."
	case errors.Is(err, mix.ErrGame):
		return "Esse jogo ainda não tem os dois times."
	}
	return "Não consegui salvar. Tenta de novo."
}

// mixCallback trata "m:id:ação[:jogo:lado]". Qualquer um do grupo pode mexer.
func (b *Bot) mixCallback(ctx context.Context, q *CallbackQuery, arg string, v *stats.View) string {
	toast, _ := b.mixClick(ctx, q, arg, v)
	return toast
}

// mixClick é o mixCallback dizendo se deu certo. q.Message falta no clique do Discord, que
// atualiza o cartão pelo espelho (discordMix).
func (b *Bot) mixClick(ctx context.Context, q *CallbackQuery, arg string, v *stats.View) (string, bool) {
	if b.Mixes == nil || q.From == nil {
		return "", false
	}
	parts := strings.Split(arg, ":")
	id, act := parts[0], ""
	if len(parts) > 1 {
		act = parts[1]
	}
	now := time.Now().UTC()
	toast := ""
	var promoted *mix.Player
	// O jogador é montado antes: o Elo lê a lista de mixes, e dentro do Update ela está travada.
	var joiner mix.Player
	if act == "in" {
		joiner = b.mixPlayer(q.From, v)
	}
	if act == "hr" {
		if q.Message == nil {
			return "O Sugerir horário fica no Telegram por enquanto.", false
		}
		return b.hourClick(ctx, q, v, now), true
	}
	updated, err := b.Mixes.Update(id, func(x *mix.Mix) error {
		switch act {
		case "in":
			toast = "Tá dentro"
			return x.Join(joiner)
		case "out":
			toast = "Saiu da lista"
			k, per := mix.Shape(len(x.Players), x.Size)
			before := k * per
			idx := x.Index(q.From.ID, "")
			if err := x.Leave(q.From.ID, ""); err != nil {
				return err
			}
			// Saiu alguém que jogava e tinha reserva: o primeiro da reserva entra no time.
			if k2, per2 := mix.Shape(len(x.Players), x.Size); idx >= 0 && idx < before && k2*per2 == before && before-1 < len(x.Players) {
				p := x.Players[before-1]
				promoted = &p
			}
			return nil
		case "draft":
			toast = "Capitães escolhendo"
			return x.StartDraft(now)
		case "pk":
			// m:id:pk:picks:i, picks é quantas escolhas já tinham saído quando o botão foi feito.
			if len(parts) < 4 || x.Draft == nil {
				return mix.ErrState
			}
			if n, err := strconv.Atoi(parts[2]); err != nil || n != x.Draft.Picks {
				return mix.ErrState
			}
			i, _ := strconv.Atoi(parts[3])
			if i < 0 || i >= len(x.Draft.Pool) {
				return mix.ErrNotIn
			}
			toast = "Escolheu " + x.Draft.Pool[i].Name
			return x.Pick(q.From.ID, x.Draft.Pool[i].Name, b.Admins[q.From.ID], now)
		case "mvp":
			if len(parts) < 4 {
				return mix.ErrState
			}
			t, _ := strconv.Atoi(parts[2])
			i, _ := strconv.Atoi(parts[3])
			if t < 0 || t >= len(x.Teams) || i < 0 || i >= len(x.Teams[t].Players) {
				return mix.ErrNotIn
			}
			toast = "Voto de MVP em " + x.Teams[t].Players[i].Name
			return x.VoteMVP(q.From.ID, x.Teams[t].Players[i].Name)
		case "go":
			// Depois do sorteio, refazer os times (e zerar o veto) é de quem marcou ou de admin.
			if x.State != mix.StateOpen && q.From.ID != x.By && !b.Admins[q.From.ID] {
				return errOnlyOpener
			}
			toast = "Times sorteados"
			return x.Draw(mrand.New(mrand.NewPCG(uint64(now.UnixNano()), uint64(q.From.ID))), now)
		case "eq":
			// Mesma regra do sorteio: depois dos times, só quem marcou ou admin.
			if x.State != mix.StateOpen && q.From.ID != x.By && !b.Admins[q.From.ID] {
				return errOnlyOpener
			}
			toast = "Times equilibrados"
			return x.Equalize(now)
		case "open":
			if q.From.ID != x.By && !b.Admins[q.From.ID] {
				return errOnlyOpener
			}
			toast = "Lista aberta de novo"
			return x.Reopen()
		case "x":
			toast = "Mix cancelado"
			return x.Cancel()
		case "undo":
			toast = "Placar desfeito"
			return x.Undo()
		case "b":
			// m:id:b:n:mapa, n é o número do ban que o botão mostrava.
			if len(parts) < 4 || x.Veto == nil {
				return mix.ErrState
			}
			if n, err := strconv.Atoi(parts[2]); err != nil || n != len(x.Veto.Bans) {
				return mix.ErrState
			}
			if err := x.BanMap(q.From.ID, userName(q.From), parts[3], b.Admins[q.From.ID]); err != nil {
				if errors.Is(err, mix.ErrNotTurn) && x.Veto != nil {
					return fmt.Errorf("%w: agora é a vez do %s", err, x.Teams[x.Veto.Turn()].Name)
				}
				return err
			}
			toast = web.MapName(parts[3]) + " banido"
			if x.Veto.Done() {
				toast = "Veto fechado: " + web.MapName(x.Map)
			}
			return nil
		case "veto":
			if q.From.ID != x.By && !b.Admins[q.From.ID] {
				return errOnlyOpener
			}
			toast = "Veto de mapas começou"
			return x.StartVeto()
		case "v":
			if len(parts) < 3 {
				return mix.ErrState
			}
			if k, _ := mix.Shape(len(x.Players), x.Size); x.Map == "" && x.AutoVeto(k) {
				return errVoteVeto
			}
			toast = "Voto em " + web.MapName(parts[2])
			return x.Vote(q.From.ID, parts[2])
		case "rematch":
			toast = "rematch"
			return nil
		case "w":
			if len(parts) < 4 {
				return mix.ErrGame
			}
			gi, _ := strconv.Atoi(parts[2])
			side, _ := strconv.Atoi(parts[3])
			if gi != x.Next() {
				return mix.ErrState
			}
			if err := x.Result(gi, side, 0, 0, "", false, now); err != nil {
				return err
			}
			w := x.Games[gi].Winner
			toast = "Vitória do " + x.Teams[w].Name
			return nil
		}
		return mix.ErrState
	})
	if err != nil {
		return mixErr(err), false
	}
	if promoted != nil && promoted.TG > 0 {
		b.send(ctx, promoted.TG, fmt.Sprintf("Abriu vaga no mix e você saiu da reserva. Tá no time agora. %s/mix/%s", b.Site, updated.ID), 0)
	}
	if act == "rematch" {
		if cur, ok := b.Mixes.Active(updated.Chat, now); ok {
			b.postMix(ctx, cur, 0)
			return "Já tem mix valendo aqui", false
		}
		nm := mix.Rematch(updated, now)
		nm.By, nm.ByName = q.From.ID, userName(q.From)
		if err := b.Mixes.Add(nm); err != nil {
			return "Não consegui abrir a revanche", false
		}
		b.changedMix()
		b.postMix(ctx, nm, 0)
		return "Revanche aberta", true
	}
	b.changedMix()
	if !b.mixAlive(updated.ID) {
		return mixErr(mix.ErrNotFound), false
	}
	if q.Message != nil && updated.Msg != q.Message.MessageID {
		// Clique numa cópia antiga do cartão: troca a antiga pelo estado atual.
		b.replace(ctx, q.Message, b.mixCard(updated, b.mixClips(updated.ID)))
		b.discordMix(ctx, updated)
		return toast, true
	}
	b.editMix(ctx, updated)
	return toast, true
}

// checkMixes procura no Leetify o placar dos jogos que ainda esperam resultado.
func (b *Bot) checkMixes(ctx context.Context, v *stats.View, now time.Time) {
	if b.Mixes == nil || v == nil {
		return
	}
	lookup := func(steam string) []store.PlayerMatch {
		if p := v.ByID[steam]; p != nil {
			return p.Matches
		}
		return nil
	}
	for _, m := range b.Mixes.List() {
		if m.State != mix.StateClosed || now.Sub(m.ClosedAt) > mix.ClipWindow {
			continue
		}
		var lines []string
		updated, err := b.Mixes.Update(m.ID, func(x *mix.Mix) error {
			for range x.Games {
				gi := x.Next()
				side, sa, sb, match, ok := x.Detect(gi, lookup)
				if !ok {
					break
				}
				// Veto ainda aberto: o mapa fica o da partida que o Leetify viu.
				x.PlayedOn(matchMap(*x, gi, match, lookup))
				if err := x.Result(gi, side, sa, sb, match, true, now); err != nil {
					return err
				}
				lines = append(lines, gameLine(*x, gi))
			}
			if len(lines) == 0 {
				return mix.ErrState
			}
			return nil
		})
		if err != nil {
			continue
		}
		b.changedMix()
		b.editMix(ctx, updated)
		text := "Peguei no Leetify:\n" + strings.Join(lines, "\n")
		if c := updated.Champion(); c >= 0 {
			text += fmt.Sprintf("\n\n%s campeão!", teamName(updated, c))
		}
		b.send(ctx, updated.Chat, text, updated.Msg)
	}
}

// clipMix é o id do mix em que quem mandou o clipe acabou de jogar.
func (b *Bot) clipMix(u *User) string {
	if b.Mixes == nil || u == nil {
		return ""
	}
	if m, ok := b.Mixes.ForClip(u.ID, time.Now().UTC()); ok {
		return m.ID
	}
	return ""
}

// mapPool são os mapas para votar: os que a matilha mais joga, até seis.
func (b *Bot) mapPool() []string {
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	var out []string
	if v != nil {
		for _, m := range v.Maps {
			if len(out) == 6 {
				break
			}
			if _, ok := mix.FindMap(m.Map); ok || strings.HasPrefix(m.Map, "de_") {
				out = append(out, m.Map)
			}
		}
	}
	if len(out) == 0 {
		out = []string{"de_mirage", "de_inferno", "de_nuke", "de_ancient", "de_anubis", "de_dust2"}
	}
	return out
}

// voteKB são os botões de voto de mapa, três por linha, com a contagem.
func (b *Bot) voteKB(m mix.Mix) Keyboard {
	count := m.VoteCount()
	var kb Keyboard
	var row []Button
	for _, mp := range b.mapPool() {
		label := web.MapName(mp)
		if n := count[mp]; n > 0 {
			label += fmt.Sprintf(" (%d)", n)
		}
		row = append(row, Button{Text: label, Data: "m:" + m.ID + ":v:" + mp})
		if len(row) == 3 {
			kb = append(kb, row)
			row = nil
		}
	}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	return kb
}

// voteLine resume os votos de mapa do cartão.
func voteLine(m mix.Mix) string {
	count := m.VoteCount()
	if len(count) == 0 {
		return "Vota no mapa nos botões. No sorteio vale o mais votado."
	}
	maps := make([]string, 0, len(count))
	for mp := range count {
		maps = append(maps, mp)
	}
	slices.SortFunc(maps, func(a, b string) int {
		if count[a] != count[b] {
			return count[b] - count[a]
		}
		return strings.Compare(a, b)
	})
	parts := make([]string, len(maps))
	for i, mp := range maps {
		parts[i] = fmt.Sprintf("%s %d", esc(web.MapName(mp)), count[mp])
	}
	return "Votos de mapa: " + strings.Join(parts, ", ") + "."
}

// mixMention marca alguém do Telegram pelo id, sem precisar de @.
func mixMention(p mix.Player) string {
	if p.TG <= 0 {
		return esc(p.Name)
	}
	return fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, p.TG, esc(p.Name))
}

// remindMixes manda o lembrete 15 minutos antes do horário do mix e o aviso na hora,
// marcando quem está na lista.
func (b *Bot) remindMixes(ctx context.Context, now time.Time) {
	if b.Mixes == nil {
		return
	}
	for _, m := range b.Mixes.List() {
		if m.At.IsZero() || (m.State != mix.StateOpen && m.State != mix.StateClosed) || now.After(m.At.Add(30*time.Minute)) {
			continue
		}
		var text string
		updated, err := b.Mixes.Update(m.ID, func(x *mix.Mix) error {
			switch {
			case !x.Started && !now.Before(x.At):
				x.Started, x.Reminded = true, true
				text = "Hora do mix."
			case !x.Reminded && !now.Before(x.At.Add(-15*time.Minute)):
				x.Reminded = true
				text = "Mix em 15 minutos."
			default:
				return mix.ErrState
			}
			return nil
		})
		if err != nil {
			continue
		}
		names := make([]string, len(updated.Players))
		for i, p := range updated.Players {
			names[i] = mixMention(p)
		}
		if len(names) > 0 {
			text += " " + strings.Join(names, ", ")
		}
		if updated.Need() > 0 {
			text += fmt.Sprintf("\nAinda faltam %d pro %dx%d.", updated.Need(), updated.Size, updated.Size)
		}
		b.send(ctx, updated.Chat, text, updated.Msg)
	}
}

// expiredCard é o cartão do lobby que passou da data: só texto, sem botões.
func expiredCard(m mix.Mix) Out {
	var sb strings.Builder
	sb.WriteString(mixHead(m))
	sb.WriteString("\n<b>Mix expirado</b>\n")
	if !m.At.IsZero() {
		fmt.Fprintf(&sb, "O horário marcado (%s) passou há mais de %s sem placar anotado, então o lobby saiu do site.",
			m.At.In(brt).Format("02/01 às 15:04"), hoursText(mix.LateGrace))
	} else {
		fmt.Fprintf(&sb, "O lobby ficou %s aberto sem placar anotado, então saiu do site.", hoursText(mix.StaleAfter))
	}
	if len(m.Players) > 0 {
		sb.WriteString("\n\nEstavam na lista: " + names(m.Players, true))
	}
	sb.WriteString("\n\nPra jogar, marque outro com <code>/mix</code>.")
	return Out{Text: sb.String()}
}

const (
	// expireCardFor: só o cartão de quem venceu há menos que isso vira "Mix expirado".
	// O mais velho sai do arquivo calado, porque ninguém mais olha para aquele cartão.
	expireCardFor = 48 * time.Hour
	// expireEdits é o máximo de cartões editados por ciclo, para não estourar o limite do
	// Telegram no grupo (e derrubar os outros avisos). O resto fica para o próximo ciclo.
	expireEdits = 5
)

// expireMixes tira os lobbies que passaram da data sem placar e troca o cartão de cada um
// pelo aviso, sem botões. Mix com clipe ligado foi jogado e fica. O lobby só sai do arquivo
// depois de o cartão ser editado: se o Telegram pedir calma (429) ou a rede falhar, ele
// espera o próximo ciclo. Mensagem que não dá mais para editar (apagada, por exemplo) não segura o lobby.
func (b *Bot) expireMixes(ctx context.Context, now time.Time) {
	if b.Mixes == nil {
		return
	}
	b.mixMu.Lock()
	defer b.mixMu.Unlock()
	played := b.clipMixIDs()
	var drop []string
	edited := map[string]bool{}
	n, hold := 0, false
	for _, m := range b.Mixes.Expiring(now) {
		switch {
		case played[m.ID]:
			continue
		case m.Chat == 0 || m.Msg == 0 || now.Sub(m.ExpiresAt()) > expireCardFor:
			drop = append(drop, m.ID)
			continue
		case hold || n == expireEdits:
			continue
		}
		n++
		if err := b.TG.Edit(ctx, m.Chat, m.Msg, expiredCard(m)); err != nil {
			var ae *APIError
			if !errors.As(err, &ae) || ae.Code == http.StatusTooManyRequests {
				b.Log.Info("cartão do mix expirado fica para o próximo ciclo", "id", m.ID, "err", err)
				hold = true
				continue
			}
			b.Log.Info("não deu para editar o mix expirado", "id", m.ID, "err", err)
		} else {
			edited[m.ID] = true
		}
		b.discordMixOut(ctx, m, expiredCard(m), true)
		drop = append(drop, m.ID)
	}
	if len(drop) == 0 {
		return
	}
	gone, err := b.Mixes.Drop(now, drop)
	if err != nil {
		b.Log.Warn("não consegui tirar os mixes vencidos", "err", err)
		return
	}
	out := map[string]bool{}
	for _, m := range gone {
		out[m.ID] = true
		b.Log.Info("mix expirado", "id", m.ID)
	}
	// Ganhou placar ou voltou a valer entre a edição e a gravação: o cartão normal volta.
	for id := range edited {
		if m, ok := b.Mixes.Get(id); ok && !out[id] {
			b.editMixLocked(ctx, m)
		}
	}
	if len(gone) > 0 {
		b.changedMix()
	}
}

// clipMixIDs são os mixes com clipe ligado.
func (b *Bot) clipMixIDs() map[string]bool {
	out := map[string]bool{}
	if b.Subs == nil {
		return out
	}
	for _, c := range b.Subs.List() {
		if c.MixID != "" {
			out[c.MixID] = true
		}
	}
	return out
}

// draftCard é o cartão enquanto os capitães escolhem.
func (b *Bot) draftCard(m mix.Mix) Out {
	var sb strings.Builder
	sb.WriteString(mixHead(m))
	sb.WriteString("\n<b>Capitães escolhendo</b>\n\n")
	total := len(m.Draft.Pool)
	for _, t := range m.Teams {
		total += len(t.Players)
	}
	sb.WriteString(teamsTable(m, []int{(total + 1) / 2, total / 2}))
	turn := m.Draft.Turn()
	fmt.Fprintf(&sb, "\nVez de <b>%s</b>, do %s %s.", esc(m.Teams[turn].Players[0].Name), mix.Icon(turn), m.Teams[turn].Name)
	fmt.Fprintf(&sb, "\nFalta escolher: %s", names(m.Draft.Pool, false))
	if len(m.Bench) > 0 {
		fmt.Fprintf(&sb, "\n<b>Reserva:</b> %s", names(m.Bench, false))
	}
	if m.Map == "" && m.AutoVeto(2) {
		sb.WriteString("\nDepois da escolha, os capitães vetam os mapas.")
	}
	var kb Keyboard
	var row []Button
	for i, p := range m.Draft.Pool {
		row = append(row, Button{Text: p.Name, Data: fmt.Sprintf("m:%s:pk:%d:%d", m.ID, m.Draft.Picks, i)})
		if len(row) == 3 {
			kb = append(kb, row)
			row = nil
		}
	}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	kb = append(kb, []Button{{Text: "Voltar pra lista", Data: "m:" + m.ID + ":open"}, {Text: "Cancelar", Data: "m:" + m.ID + ":x"}})
	return Out{Text: sb.String(), KB: kb}
}

// matchMap é o mapa da partida do Leetify que deu o placar do jogo gi, ou "".
func matchMap(m mix.Mix, gi int, id string, lookup mix.Matches) string {
	g := m.Games[gi]
	for _, t := range []int{g.A, g.B} {
		if t < 0 || t >= len(m.Teams) {
			continue
		}
		for _, p := range m.Teams[t].Players {
			if p.Steam == "" {
				continue
			}
			for _, pm := range lookup(p.Steam) {
				if pm.ID == id && pm.Map != "" {
					return pm.Map
				}
			}
		}
	}
	return ""
}
