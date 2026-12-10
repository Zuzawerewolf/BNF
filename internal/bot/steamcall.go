package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

// mixCallMin é quantos da matilha precisam estar no CS2 ao mesmo tempo para a bot chamar mix.
const mixCallMin = 4

func (b *Bot) lobbyURL(p *stats.Player) string {
	return fmt.Sprintf("%s/lobby/%s?l=%s", b.Site, p.ID, p.Lobby)
}

// mixCall é a mensagem que chama a matilha para um mix quando muita gente está jogando.
func (b *Bot) mixCall(playing []*stats.Player) Out {
	names := make([]string, len(playing))
	for i, p := range playing {
		names[i] = "<b>" + esc(p.Name) + "</b>"
	}
	who := strings.Join(names[:len(names)-1], ", ") + " e " + names[len(names)-1]
	o := Out{Text: fmt.Sprintf("%d da matilha no CS2 agora: %s.\nBora um mix?", len(playing), who)}
	o.KB = append(Keyboard{{{Text: "Marcar mix", Data: "M:new"}}}, b.lobbyRows(playing)...)
	return o
}

// lobbyRows põe os botões de lobby aberto, dois por linha.
func (b *Bot) lobbyRows(playing []*stats.Player) Keyboard {
	var kb Keyboard
	var row []Button
	for _, p := range playing {
		if p.Lobby == "" {
			continue
		}
		row = append(row, Button{Text: "Lobby do " + p.Name, URL: b.lobbyURL(p)})
		if len(row) == 2 {
			kb = append(kb, row)
			row = nil
		}
	}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	return kb
}

// playingCooldown segura um novo aviso de "jogando agora" depois do último,
// para quem fecha e abre o jogo não virar spam no grupo.
const playingCooldown = 90 * time.Minute

// claimPlaying decide se sai o aviso de que a matilha está no CS2 agora.
// Sai quando min ou mais (o mesmo limiar do aviso de partida) abrem o jogo ao mesmo tempo,
// uma vez por sessão: só volta a avisar depois que o grupo cai abaixo de min e passa o cooldown.
// Precisa de b.mu travado.
func (s *State) claimPlaying(v *stats.View, now time.Time, min int) []*stats.Player {
	var playing []*stats.Player
	for _, p := range v.Players {
		// Quem está fora do ranking não entra no aviso nem conta para ele sair.
		if p.Playing && !p.Guest && !p.Unranked {
			playing = append(playing, p)
		}
	}
	if len(playing) < min {
		s.Online = nil
		return nil
	}
	if len(s.Online) > 0 {
		return nil
	}
	if s.OnlineAt > 0 && now.Sub(time.Unix(s.OnlineAt, 0)) < playingCooldown {
		return nil
	}
	s.Online = make([]string, len(playing))
	for i, p := range playing {
		s.Online[i] = p.ID
	}
	s.OnlineAt = now.Unix()
	return playing
}

// playingCall é o aviso de que a matilha abriu o CS2. Quem divide o mesmo lobby aparece como juntos.
func (b *Bot) playingCall(playing []*stats.Player) Out {
	names := make([]string, len(playing))
	lobbies := map[string]int{}
	for i, p := range playing {
		names[i] = "<b>" + esc(p.Name) + "</b>"
		if p.Lobby != "" {
			lobbies[p.Lobby]++
		}
	}
	who := strings.Join(names[:len(names)-1], ", ") + " e " + names[len(names)-1]
	text := fmt.Sprintf("%d da matilha no CS2 agora: %s.", len(playing), who)
	for _, n := range lobbies {
		if n == len(playing) {
			text = fmt.Sprintf("%s estão jogando juntos no CS2 agora.", who)
			break
		}
	}
	o := Out{Text: text}
	o.KB = append(Keyboard{{{Text: "Abrir o site", URL: b.Site}}}, b.lobbyRows(playing)...)
	return o
}

// claimMixCall decide para quais grupos sai o chamado agora: uma vez por dia por grupo,
// só com mixCallMin ou mais jogando e sem mix valendo ali. Precisa de b.mu travado.
func (b *Bot) claimMixCall(v *stats.View, now time.Time) ([]int64, []*stats.Player) {
	var playing []*stats.Player
	for _, p := range v.Players {
		if p.Playing && !p.Guest && !p.Unranked {
			playing = append(playing, p)
		}
	}
	if len(playing) < mixCallMin {
		return nil, nil
	}
	day := now.In(brt).Format("2006-01-02")
	var chats []int64
	for id := range b.state.Chats {
		if id >= 0 {
			continue
		}
		if b.Mixes != nil {
			if _, ok := b.Mixes.Active(id, now); ok {
				continue
			}
		}
		key := fmt.Sprintf("mixcall:%d:%s", id, day)
		if _, done := b.state.Announced[key]; done {
			continue
		}
		b.state.Announced[key] = now.Unix()
		chats = append(chats, id)
	}
	return chats, playing
}

// mixFromCall cria o mix pelo botão do chamado e troca o chamado pelo cartão do mix.
func (b *Bot) mixFromCall(ctx context.Context, q *CallbackQuery, v *stats.View) string {
	if b.Mixes == nil || q.From == nil || q.Message == nil {
		return ""
	}
	now := time.Now().UTC()
	if cur, ok := b.Mixes.Active(q.Message.Chat.ID, now); ok {
		b.postMix(ctx, cur, 0)
		return "Já tem mix valendo aqui"
	}
	nm := mix.New("agora", now)
	nm.Chat, nm.Msg, nm.By, nm.ByName = q.Message.Chat.ID, q.Message.MessageID, q.From.ID, userName(q.From)
	nm.Join(b.mixPlayer(q.From, v))
	if err := b.Mixes.Add(nm); err != nil {
		return "Não consegui marcar o mix"
	}
	b.changedMix()
	b.replace(ctx, q.Message, b.mixCard(nm, 0))
	return "Mix marcado"
}

// claimBans separa os bans de adversário que ainda não saíram. Precisa de b.mu travado.
func (b *Bot) claimBans(v *stats.View, now time.Time) []string {
	var out []string
	for _, ban := range v.Banned {
		key := fmt.Sprintf("ban:%s:%d:%d", ban.ID, ban.VAC, ban.Game)
		if _, done := b.state.Announced[key]; done {
			continue
		}
		b.state.Announced[key] = now.Unix()
		if !ban.Live(now) || !b.state.Ready || len(out) >= 3 {
			continue
		}
		out = append(out, banText(v, ban))
	}
	return out
}

func banText(v *stats.View, ban stats.BannedOpp) string {
	kind := "VAC"
	if ban.VAC == 0 {
		kind = "ban de jogo"
	}
	with := "a matilha"
	if len(ban.With) > 0 {
		names := make([]string, len(ban.With))
		for i, n := range ban.With {
			names[i] = "<b>" + esc(n) + "</b>"
		}
		with = names[0]
		if len(names) > 1 {
			with = strings.Join(names[:len(names)-1], ", ") + " e " + names[len(names)-1]
		}
	}
	m := ban.Match
	score := fmt.Sprintf("%d a %d", m.MyScore, m.TheirScore)
	result := map[string]string{"win": "a matilha ganhou " + score, "loss": "a matilha perdeu " + score, "tie": "empate " + score}[m.Outcome]
	return fmt.Sprintf("<b>%s</b> levou %s. Jogou contra %s na %s em %s (%s).",
		esc(ban.Name), kind, with, esc(web.MapName(m.Map)), m.FinishedAt.In(brt).Format("02/01"), result)
}

// weekHoursLine é a linha de quem mais jogou nos últimos 7 dias, para o aviso semanal.
func weekHoursLine(v *stats.View) string {
	var best *stats.Player
	for _, p := range v.Players {
		if !p.Guest && !p.Unranked && p.Hours7 != nil && (best == nil || *p.Hours7 > *best.Hours7) {
			best = p
		}
	}
	if best == nil || *best.Hours7 < 3 {
		return ""
	}
	return fmt.Sprintf("\nMais horas de CS2 na semana: <b>%s</b>, %.0f h.", esc(best.Name), *best.Hours7)
}
