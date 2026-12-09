package bot

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/card"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/steam"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

var mesesPT = []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}

// monthBounds devolve o começo do mês de t e do mês seguinte, no horário de Brasília.
func monthBounds(t time.Time) (time.Time, time.Time) {
	t = t.In(brt)
	start := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, brt)
	return start, start.AddDate(0, 1, 0)
}

// monthStats são os números do mês da matilha.
type monthStats struct {
	start               time.Time
	top                 []*stats.Player
	topValue            []string
	games, wins, losses int
	most, aces, kd      *monthRow
	bestMap             string
	mapWins, mapGames   int
}

type monthRow struct {
	p                    *stats.Player
	games, kills, deaths int
	aces                 int
}

func (r monthRow) kdv() float64 { return float64(r.kills) / float64(max(1, r.deaths)) }

func computeMonth(v *stats.View, start, end time.Time) monthStats {
	ms := monthStats{start: start}
	if r := v.Ranking("nota"); r != nil {
		for _, e := range r.Entries[:min(3, len(r.Entries))] {
			ms.top = append(ms.top, v.ByID[e.ID])
			ms.topValue = append(ms.topValue, web.FormatValue(e.Value, r.Def.Unit, r.Def.Digits))
		}
	}
	in := func(t time.Time) bool { return !t.Before(start) && t.Before(end) }
	type mapRow struct{ games, wins int }
	maps := map[string]*mapRow{}
	for _, it := range v.Feed {
		if !in(it.At) {
			continue
		}
		ms.games++
		switch it.Outcome {
		case "win":
			ms.wins++
		case "loss":
			ms.losses++
		}
		if it.Map != "" {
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
	}
	var rows []monthRow
	for _, p := range v.Players {
		if p.Unranked {
			continue
		}
		r := monthRow{p: p}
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
	pick := func(better func(a, b monthRow) bool, ok func(monthRow) bool) *monthRow {
		var out *monthRow
		for i := range rows {
			if ok(rows[i]) && (out == nil || better(rows[i], *out)) {
				out = &rows[i]
			}
		}
		return out
	}
	ms.most = pick(func(a, b monthRow) bool { return a.games > b.games }, func(monthRow) bool { return true })
	ms.aces = pick(func(a, b monthRow) bool { return a.aces > b.aces }, func(x monthRow) bool { return x.aces > 0 })
	ms.kd = pick(func(a, b monthRow) bool { return a.kdv() > b.kdv() }, func(x monthRow) bool { return x.games >= 10 })
	names := make([]string, 0, len(maps))
	for k := range maps {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		m := maps[k]
		if m.games < 5 {
			continue
		}
		if ms.bestMap == "" || m.wins*ms.mapGames > ms.mapWins*m.games {
			ms.bestMap, ms.mapWins, ms.mapGames = k, m.wins, m.games
		}
	}
	return ms
}

// monthlyText é o fechamento em texto, para a legenda e para quando a imagem falha.
func monthlyText(v *stats.View, start, end time.Time, site string) string {
	ms := computeMonth(v, start, end)
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>Fechamento de %s</b>\n\n", mesesPT[start.Month()-1])
	if len(ms.top) > 0 {
		sb.WriteString("Top 3 da Nota do Grupo\n")
		for i, p := range ms.top {
			fmt.Fprintf(&sb, "%d. <b>%s</b>, %s\n", i+1, esc(p.Name), ms.topValue[i])
		}
		sb.WriteString("\n")
	}
	if ms.games == 0 {
		sb.WriteString("Ninguém da matilha jogou partida registrada no mês.\n")
		fmt.Fprintf(&sb, "\n%s/ranks", site)
		return sb.String()
	}
	fmt.Fprintf(&sb, "No mês, a matilha jogou %d partidas e ganhou %d (%d%%), com %d derrotas.\n", ms.games, ms.wins, 100*ms.wins/ms.games, ms.losses)
	if ms.most != nil {
		fmt.Fprintf(&sb, "Quem mais jogou: <b>%s</b>, %d partidas.\n", esc(ms.most.p.Name), ms.most.games)
	}
	if ms.aces != nil {
		fmt.Fprintf(&sb, "Mais aces: <b>%s</b>, %d.\n", esc(ms.aces.p.Name), ms.aces.aces)
	}
	if ms.kd != nil {
		fmt.Fprintf(&sb, "Melhor K/D (10 partidas ou mais): <b>%s</b>, %.2f.\n", esc(ms.kd.p.Name), ms.kd.kdv())
	}
	if ms.bestMap != "" {
		fmt.Fprintf(&sb, "Melhor mapa: %s, %d vitórias em %d partidas.\n", esc(web.MapName(ms.bestMap)), ms.mapWins, ms.mapGames)
	}
	fmt.Fprintf(&sb, "\n%s/ranks", site)
	return sb.String()
}

// monthlyCard desenha o fechamento como imagem.
func (b *Bot) monthlyCard(ctx context.Context, v *stats.View, start, end time.Time) ([]byte, error) {
	ms := computeMonth(v, start, end)
	m := card.Monthly{
		Title:    "Fechamento de " + mesesPT[start.Month()-1],
		Subtitle: "Bad News Furs · CS2 da matilha",
		Footer:   strings.TrimPrefix(strings.TrimPrefix(b.Site, "https://"), "http://"),
	}
	for i, p := range ms.top {
		m.Top = append(m.Top, card.Podium{Name: p.Name, Value: ms.topValue[i], Avatar: fetchAvatar(ctx, p.AvatarFull)})
	}
	if ms.games > 0 {
		m.Tiles = append(m.Tiles,
			card.Tile{Label: "PARTIDAS NO MÊS", Value: fmt.Sprint(ms.games), Sub: fmt.Sprintf("%d vitórias, %d derrotas", ms.wins, ms.losses)},
			card.Tile{Label: "VITÓRIAS", Value: fmt.Sprintf("%d%%", 100*ms.wins/ms.games), Sub: "da matilha no mês"})
	}
	if ms.most != nil {
		m.Tiles = append(m.Tiles, card.Tile{Label: "QUEM MAIS JOGOU", Value: ms.most.p.Name, Sub: fmt.Sprintf("%d partidas", ms.most.games)})
	}
	if ms.kd != nil {
		m.Tiles = append(m.Tiles, card.Tile{Label: "MELHOR K/D", Value: ms.kd.p.Name, Sub: fmt.Sprintf("%.2f em %d partidas", ms.kd.kdv(), ms.kd.games)})
	}
	if ms.aces != nil {
		m.Tiles = append(m.Tiles, card.Tile{Label: "MAIS ACES", Value: ms.aces.p.Name, Sub: fmt.Sprintf("%d no mês", ms.aces.aces)})
	}
	if ms.bestMap != "" {
		m.Tiles = append(m.Tiles, card.Tile{Label: "MELHOR MAPA", Value: web.MapName(ms.bestMap), Sub: fmt.Sprintf("%d vitórias em %d", ms.mapWins, ms.mapGames)})
	}
	return card.RenderMonthly(m)
}

// fetchAvatar baixa a foto da Steam para o card. Só aceita a CDN de avatares.
func fetchAvatar(ctx context.Context, u string) image.Image {
	if steam.SafeAvatar(u) == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil
	}
	img, _, err := image.Decode(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil
	}
	return img
}

// sendMonthly manda o fechamento como foto com a legenda curta; se a imagem falhar, vai o texto.
func (b *Bot) sendMonthly(ctx context.Context, chat int64, v *stats.View, start, end time.Time, prefix string) {
	png, err := b.monthlyCard(ctx, v, start, end)
	if err == nil {
		caption := prefix + "<b>Fechamento de " + mesesPT[start.Month()-1] + "</b>\nTudo no site: " + b.Site + "/ranks"
		if err = b.TG.SendPhotoFile(ctx, chat, png, caption); err == nil {
			return
		}
		b.Log.Warn("card do fechamento não foi", "err", err)
	} else {
		b.Log.Warn("não consegui desenhar o fechamento", "err", err)
	}
	b.send(ctx, chat, prefix+monthlyText(v, start, end, b.Site), 0)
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
	b.sendMonthly(ctx, m.From.ID, v, start, end, "Prévia, só pra você.\n")
}
