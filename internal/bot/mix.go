package bot

import (
	"context"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/card"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

// guestRating é a nota de quem não tem Nota do Grupo, usada só no sorteio.
const guestRating = 50.0

// rating é a Nota do Grupo de alguém da matilha, ou a mediana da matilha para quem é de fora.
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
		if s := p.ScoreValue(); s != nil {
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

// mixCard é a mensagem do mix no grupo. A mesma mensagem muda a cada clique.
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
		if m.ByName != "" {
			fmt.Fprintf(&sb, "\nMarcado por %s", esc(m.ByName))
		}
		k, per := mix.Shape(len(m.Players), m.Size)
		playing := k * per
		if len(m.Players) <= 2*m.Size {
			fmt.Fprintf(&sb, "\n\n<b>Lista</b> · %d/%d\n", len(m.Players), 2*m.Size)
		} else {
			fmt.Fprintf(&sb, "\n\n<b>Lista</b> · %d pessoas\n", len(m.Players))
		}
		if len(m.Players) == 0 {
			sb.WriteString("Ninguém ainda. Toca em Tô dentro pra entrar.\n")
		}
		for i, p := range m.Players {
			if i == playing && playing > 0 {
				sb.WriteString("\n<b>Reserva</b>\n")
			}
			line := playerLabel(p)
			if b.playingNow(p) {
				line += " · no CS2"
			}
			fmt.Fprintf(&sb, "%d. %s\n", i+1, line)
		}
		sb.WriteString("\n")
		switch n := m.Need(); {
		case n > 0 && len(m.Players) >= 4:
			fmt.Fprintf(&sb, "Faltam %d pro %dx%d. Se fechar agora, vira %dx%d.", n, m.Size, m.Size, per, per)
		case n > 0:
			fmt.Fprintf(&sb, "Faltam %d pro %dx%d.", n, m.Size, m.Size)
		case k > 2:
			fmt.Fprintf(&sb, "Dá pra %d times. Se sortear agora, vira mini torneio.", k)
		default:
			sb.WriteString("Lista fechada. Quem entrar agora fica na reserva.")
		}
		if m.Map == "" {
			if line := voteLine(m); line != "" {
				sb.WriteString("\n" + line)
			}
		}
		kb := Keyboard{
			{{Text: "Tô dentro", Data: "m:" + id + ":in"}, {Text: "Sair", Data: "m:" + id + ":out"}},
		}
		if m.Map == "" {
			kb = append(kb, b.voteKB(m)...)
		}
		if len(m.Players) >= 2 {
			kb = append(kb, []Button{{Text: "Sortear times", Data: "m:" + id + ":go"}, {Text: "Capitães escolhem", Data: "m:" + id + ":draft"}})
		}
		kb = append(kb, []Button{site, {Text: "Cancelar", Data: "m:" + id + ":x"}})
		return Out{Text: sb.String(), KB: kb}
	}

	if m.State == mix.StateDraft && m.Draft != nil {
		return b.draftCard(m)
	}
	champ := m.Champion()
	if champ >= 0 {
		t := m.Teams[champ]
		names := make([]string, len(t.Players))
		for i, p := range t.Players {
			names[i] = esc(p.Name)
		}
		fmt.Fprintf(&sb, "\n\n<b>%s campeão!</b>\n%s\n", teamName(m, champ), strings.Join(names, ", "))
	}
	sb.WriteString("\n")
	for i, t := range m.Teams {
		names := make([]string, len(t.Players))
		for j, p := range t.Players {
			names[j] = playerLabel(p)
		}
		fmt.Fprintf(&sb, "\n%s <b>%s</b> · nota %.0f\n%s\n", mix.Icon(i), t.Name, t.Rating(), strings.Join(names, ", "))
	}
	if len(m.Bench) > 0 {
		names := make([]string, len(m.Bench))
		for i, p := range m.Bench {
			names[i] = playerLabel(p)
		}
		fmt.Fprintf(&sb, "\n<b>Reserva:</b> %s\n", strings.Join(names, ", "))
	}
	sb.WriteString("\n<b>Jogos</b>\n")
	for i := range m.Games {
		sb.WriteString(gameLine(m, i) + "\n")
	}
	if clips > 0 {
		word := "clipes"
		if clips == 1 {
			word = "clipe"
		}
		fmt.Fprintf(&sb, "\n%d %s do mix no site.", clips, word)
	}

	var kb Keyboard
	if next := m.Next(); next >= 0 {
		g := m.Games[next]
		sb.WriteString("\nPra anotar o placar: <code>/placar 13 9</code>, na ordem do jogo. Se a partida aparecer no Leetify, eu anoto sozinho.")
		kb = append(kb, []Button{
			{Text: "" + m.Teams[g.A].Name + " ganhou", Data: fmt.Sprintf("m:%s:w:%d:0", id, next)},
			{Text: "" + m.Teams[g.B].Name + " ganhou", Data: fmt.Sprintf("m:%s:w:%d:1", id, next)},
		})
	}
	played := slices.ContainsFunc(m.Games, mix.Game.Played)
	if !played {
		kb = append(kb, []Button{{Text: "Sortear de novo", Data: "m:" + id + ":go"}, {Text: "Voltar pra lista", Data: "m:" + id + ":open"}})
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
	id, err := b.TG.SendMsg(ctx, m.Chat, b.mixCard(m, b.mixClips(m.ID)), reply)
	if err != nil {
		b.Log.Warn("não consegui mandar o mix", "err", err)
		return
	}
	old := m.Msg
	if _, err := b.Mixes.Update(m.ID, func(x *mix.Mix) error { x.Msg = id; return nil }); err != nil {
		b.Log.Warn("não consegui guardar a mensagem do mix", "err", err)
	}
	if old != 0 && old != id {
		b.TG.Delete(ctx, m.Chat, old)
	}
}

// editMix atualiza o cartão no lugar.
func (b *Bot) editMix(ctx context.Context, m mix.Mix) {
	b.mixPhotos(m)
	if m.Msg == 0 {
		return
	}
	if err := b.TG.Edit(ctx, m.Chat, m.Msg, b.mixCard(m, b.mixClips(m.ID))); err != nil {
		b.Log.Info("não deu para editar o mix", "err", err)
	}
}

func mixHelp() string {
	return "<b>Mix</b>\n" +
		"Marque com <code>/mix hoje 22h mirage</code>. Cada um entra pelo botão Tô dentro.\n" +
		"Os times saem no Sortear times ou no Capitães escolhem. O placar vai com <code>/placar 13 9</code> ou no botão do time.\n" +
		"No fim, tem voto de MVP e Revanche."
}

// sendMixGuide manda o passo a passo do mix em imagem; se a imagem falhar, vai o texto.
func (b *Bot) sendMixGuide(ctx context.Context, chat int64, g card.Guide, caption string, reply int64) {
	png, err := card.RenderGuide(g)
	if err == nil {
		if err = b.TG.SendPhotoFile(ctx, chat, png, caption); err == nil {
			return
		}
	}
	b.Log.Warn("guia do mix não foi em imagem", "err", err)
	b.send(ctx, chat, caption+"\n\n"+mixHelp(), reply)
}

// cmdMix trata /mix, /mix texto, /mix add nome e /mix tira nome.
func (b *Bot) cmdMix(ctx context.Context, m *Message, arg string, v *stats.View) {
	if b.Mixes == nil || m.From == nil {
		return
	}
	if m.Chat.Type == "private" {
		b.sendMixGuide(ctx, m.Chat.ID, mixGuide(b.Site), "O mix é marcado no grupo, para que todos vejam a lista.", m.MessageID)
		return
	}
	now := time.Now().UTC()
	cur, active := b.Mixes.Active(m.Chat.ID, now)
	word, rest, _ := strings.Cut(arg, " ")
	switch strings.ToLower(word) {
	case "ajuda", "help", "?":
		b.sendMixGuide(ctx, m.Chat.ID, mixGuide(b.Site), "<b>Como marcar um mix</b>", m.MessageID)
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
	cur, ok := b.Mixes.Active(m.Chat.ID, time.Now().UTC())
	if !ok || cur.State != mix.StateClosed || cur.Next() < 0 {
		b.send(ctx, m.Chat.ID, "Não tem jogo esperando placar aqui.", m.MessageID)
		return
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
		b.send(ctx, m.Chat.ID, fmt.Sprintf("Não entendi. Manda <code>/placar 13 9</code> na ordem %s × %s, ou só o nome do time que ganhou.", esc(cur.Teams[g.A].Name), esc(cur.Teams[g.B].Name)), m.MessageID)
		return
	}
	updated, err := b.Mixes.Update(cur.ID, func(x *mix.Mix) error {
		return x.Result(gi, side, sa, sb, "", false, time.Now().UTC())
	})
	if err != nil {
		b.send(ctx, m.Chat.ID, mixErr(err), m.MessageID)
		return
	}
	b.changedMix()
	b.postMix(ctx, updated, 0)
}

func mixErr(err error) string {
	switch {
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
		return "Esse mix não existe mais."
	case errors.Is(err, mix.ErrGame):
		return "Esse jogo ainda não tem os dois times."
	}
	return "Não consegui salvar. Tenta de novo."
}

// mixCallback trata "m:id:ação[:jogo:lado]". Qualquer um do grupo pode mexer.
func (b *Bot) mixCallback(ctx context.Context, q *CallbackQuery, arg string, v *stats.View) string {
	if b.Mixes == nil || q.From == nil {
		return ""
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
			if len(parts) < 3 || x.Draft == nil {
				return mix.ErrState
			}
			i, _ := strconv.Atoi(parts[2])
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
			toast = "Times sorteados"
			return x.Draw(mrand.New(mrand.NewPCG(uint64(now.UnixNano()), uint64(q.From.ID))), now)
		case "open":
			toast = "Lista aberta de novo"
			return x.Reopen()
		case "x":
			toast = "Mix cancelado"
			return x.Cancel()
		case "undo":
			toast = "Placar desfeito"
			return x.Undo()
		case "v":
			if len(parts) < 3 {
				return mix.ErrState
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
		return mixErr(err)
	}
	if promoted != nil && promoted.TG != 0 {
		b.send(ctx, promoted.TG, fmt.Sprintf("Abriu vaga no mix e você saiu da reserva. Tá no time agora. %s/mix/%s", b.Site, updated.ID), 0)
	}
	if act == "rematch" {
		if cur, ok := b.Mixes.Active(updated.Chat, now); ok {
			b.postMix(ctx, cur, 0)
			return "Já tem mix valendo aqui"
		}
		nm := mix.Rematch(updated, now)
		nm.By, nm.ByName = q.From.ID, userName(q.From)
		if err := b.Mixes.Add(nm); err != nil {
			return "Não consegui abrir a revanche"
		}
		b.changedMix()
		b.postMix(ctx, nm, 0)
		return "Revanche aberta"
	}
	b.changedMix()
	if updated.Msg != q.Message.MessageID {
		// Clique numa cópia antiga do cartão: troca a antiga pelo estado atual.
		b.replace(ctx, q.Message, b.mixCard(updated, b.mixClips(updated.ID)))
		return toast
	}
	b.editMix(ctx, updated)
	return toast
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
	if p.TG == 0 {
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

// draftCard é o cartão enquanto os capitães escolhem.
func (b *Bot) draftCard(m mix.Mix) Out {
	var sb strings.Builder
	sb.WriteString(mixHead(m))
	sb.WriteString("\n\n<b>Capitães escolhendo</b>\n")
	for i, t := range m.Teams {
		names := make([]string, len(t.Players))
		for j, p := range t.Players {
			names[j] = esc(p.Name)
		}
		fmt.Fprintf(&sb, "%s (capitão %s): %s\n", t.Name, esc(t.Players[0].Name), strings.Join(names, ", "))
		_ = i
	}
	turn := m.Draft.Turn()
	fmt.Fprintf(&sb, "\nVez de <b>%s</b>, do %s.", esc(m.Teams[turn].Players[0].Name), m.Teams[turn].Name)
	if len(m.Bench) > 0 {
		names := make([]string, len(m.Bench))
		for i, p := range m.Bench {
			names[i] = esc(p.Name)
		}
		fmt.Fprintf(&sb, "\nReserva: %s", strings.Join(names, ", "))
	}
	var kb Keyboard
	var row []Button
	for i, p := range m.Draft.Pool {
		row = append(row, Button{Text: p.Name, Data: fmt.Sprintf("m:%s:pk:%d", m.ID, i)})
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
