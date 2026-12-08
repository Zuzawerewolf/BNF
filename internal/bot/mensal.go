package bot

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

var mesesPT = []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}

// monthBounds devolve o começo do mês de t e do mês seguinte, no horário de Brasília.
func monthBounds(t time.Time) (time.Time, time.Time) {
	t = t.In(brt)
	start := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, brt)
	return start, start.AddDate(0, 1, 0)
}

// monthlyText é o fechamento do mês: top 3 da Nota do Grupo e os números da matilha no mês.
func monthlyText(v *stats.View, start, end time.Time, site string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>Fechamento de %s</b>\n\n", mesesPT[start.Month()-1])
	if r := v.Ranking("nota"); r != nil && len(r.Entries) > 0 {
		sb.WriteString("Top 3 da Nota do Grupo\n")
		for i, e := range r.Entries[:min(3, len(r.Entries))] {
			fmt.Fprintf(&sb, "%d. <b>%s</b>, %s\n", i+1, esc(v.ByID[e.ID].Name), web.FormatValue(e.Value, r.Def.Unit, r.Def.Digits))
		}
		sb.WriteString("\n")
	}
	in := func(t time.Time) bool { return !t.Before(start) && t.Before(end) }
	games, wins, losses := 0, 0, 0
	for _, it := range v.Feed {
		if !in(it.At) {
			continue
		}
		games++
		switch it.Outcome {
		case "win":
			wins++
		case "loss":
			losses++
		}
	}
	if games == 0 {
		sb.WriteString("Ninguém da matilha jogou partida registrada no mês.\n")
		fmt.Fprintf(&sb, "\n%s/ranks", site)
		return sb.String()
	}
	fmt.Fprintf(&sb, "No mês, a matilha jogou %d partidas e ganhou %d (%d%%), com %d derrotas.\n", games, wins, 100*wins/games, losses)

	type row struct {
		p                    *stats.Player
		games, kills, deaths int
		aces                 int
	}
	var rows []row
	for _, p := range v.Players {
		r := row{p: p}
		for _, m := range p.Matches {
			if in(m.FinishedAt) {
				r.games++
				r.kills += m.Kills
				r.deaths += m.Deaths
				r.aces += m.Multi5k
			}
		}
		if r.games > 0 {
			rows = append(rows, r)
		}
	}
	best := func(less func(a, b row) bool, ok func(row) bool) *row {
		var out *row
		for i := range rows {
			if ok(rows[i]) && (out == nil || less(*out, rows[i])) {
				out = &rows[i]
			}
		}
		return out
	}
	if r := best(func(a, b row) bool { return b.games > a.games }, func(row) bool { return true }); r != nil {
		fmt.Fprintf(&sb, "Quem mais jogou: <b>%s</b>, %d partidas.\n", esc(r.p.Name), r.games)
	}
	if r := best(func(a, b row) bool { return b.aces > a.aces }, func(x row) bool { return x.aces > 0 }); r != nil {
		fmt.Fprintf(&sb, "Mais aces: <b>%s</b>, %d.\n", esc(r.p.Name), r.aces)
	}
	kd := func(x row) float64 { return float64(x.kills) / float64(max(1, x.deaths)) }
	if r := best(func(a, b row) bool { return kd(b) > kd(a) }, func(x row) bool { return x.games >= 10 }); r != nil {
		fmt.Fprintf(&sb, "Melhor K/D (10 partidas ou mais): <b>%s</b>, %.2f.\n", esc(r.p.Name), kd(*r))
	}
	// Melhor mapa do mês, com 5 partidas ou mais.
	type mapRow struct{ games, wins int }
	maps := map[string]*mapRow{}
	for _, it := range v.Feed {
		if !in(it.At) || it.Map == "" {
			continue
		}
		m := maps[it.Map]
		if m == nil {
			m = &mapRow{}
			maps[it.Map] = m
		}
		m.games++
		if it.Outcome == "win" {
			m.wins++
		}
	}
	names := make([]string, 0, len(maps))
	for k := range maps {
		names = append(names, k)
	}
	slices.Sort(names)
	bestMap := ""
	for _, k := range names {
		m := maps[k]
		if m.games < 5 {
			continue
		}
		if bestMap == "" || m.wins*maps[bestMap].games > maps[bestMap].wins*m.games {
			bestMap = k
		}
	}
	if bestMap != "" {
		m := maps[bestMap]
		fmt.Fprintf(&sb, "Melhor mapa: %s, %d vitórias em %d partidas.\n", esc(web.MapName(bestMap)), m.wins, m.games)
	}
	fmt.Fprintf(&sb, "\n%s/ranks", site)
	return sb.String()
}

// claimMonthly diz se é hora do fechamento: dia 1, a partir das 9h, uma vez por mês e
// só com o fechamento ligado. Devolve o começo e o fim do mês fechado. Precisa de b.mu.
func (b *Bot) claimMonthly(now time.Time) (time.Time, time.Time, bool) {
	t := now.In(brt)
	if !b.state.MonthlyOn || t.Day() != 1 || t.Hour() < 9 {
		return time.Time{}, time.Time{}, false
	}
	key := t.Format("2006-01")
	if b.state.MonthlyKey == key {
		return time.Time{}, time.Time{}, false
	}
	b.state.MonthlyKey = key
	start, end := monthBounds(t.AddDate(0, 0, -1))
	return start, end, true
}

// cmdMensal: /mensal manda a prévia do último fechamento no privado; /mensal ligar e
// /mensal desligar mudam o envio automático. Só admin.
func (b *Bot) cmdMensal(ctx context.Context, m *Message, arg string, v *stats.View) {
	if m.From == nil || !b.Admins[m.From.ID] {
		b.send(ctx, m.Chat.ID, "Só admin mexe no fechamento do mês.", m.MessageID)
		return
	}
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "ligar":
		b.mu.Lock()
		b.state.MonthlyOn = true
		b.saveState()
		b.mu.Unlock()
		b.send(ctx, m.Chat.ID, "Fechamento do mês ligado. Sai todo dia 1, a partir das 9h, nos grupos que assinaram.", m.MessageID)
		return
	case "desligar":
		b.mu.Lock()
		b.state.MonthlyOn = false
		b.saveState()
		b.mu.Unlock()
		b.send(ctx, m.Chat.ID, "Fechamento do mês desligado.", m.MessageID)
		return
	}
	if v == nil {
		b.send(ctx, m.Chat.ID, loadingText, m.MessageID)
		return
	}
	start, end := monthBounds(time.Now().AddDate(0, -1, 0))
	text := "Prévia do fechamento (só pra você):\n\n" + monthlyText(v, start, end, b.Site)
	b.send(ctx, m.From.ID, text, 0)
}
