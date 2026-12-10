package bot

import (
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/party"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

// linha é alguém na partida, da matilha ou de fora, já com o nome que o aviso pode citar.
type linha struct {
	id      string
	nome    string
	kills   int
	deaths  int
	assists int
	rounds  int
	damage  int
	ace     int
	rating  *float64
}

func ratingOK(r *float64) bool {
	return r != nil && !math.IsNaN(*r) && !math.IsInf(*r, 0)
}

// nomeCerto usa o nome da matilha para quem está no grupo.
// Para quem é de fora, usa o nome que veio na partida. Nunca o persona atual da Steam.
func nomeCerto(v *stats.View, id, vindo string) string {
	if v != nil && v.ByID != nil {
		if p := v.ByID[id]; p != nil && p.Name != "" {
			return p.Name
		}
	}
	if vindo != "" {
		return vindo
	}
	return id
}

func linhasDaMatilha(v *stats.View, it stats.FeedItem) []linha {
	out := make([]linha, 0, len(it.Players))
	for _, fp := range it.Players {
		var p *stats.Player
		if v != nil && v.ByID != nil {
			p = v.ByID[fp.ID]
		}
		nome := fp.ID
		if p != nil && p.Name != "" {
			nome = p.Name
		}
		l := linha{id: fp.ID, nome: nome, kills: fp.Kills, deaths: fp.Deaths, ace: fp.Multi5k, rating: fp.Rating}
		if p != nil {
			for _, m := range p.Matches {
				if m.ID != it.MatchID {
					continue
				}
				l.assists, l.damage, l.rounds = m.Assists, m.Damage, m.Rounds
				if m.Multi5k > l.ace {
					l.ace = m.Multi5k
				}
				if !ratingOK(l.rating) {
					l.rating = m.Rating
				}
				break
			}
		}
		out = append(out, l)
	}
	return out
}

// linhasDaPartida usa o board quando a partida completa já está na view.
// Sem board, fica só quem a matilha tem no feed.
func linhasDaPartida(v *stats.View, it stats.FeedItem) []linha {
	if v != nil && v.Boards != nil {
		if b, ok := v.Boards[it.MatchID]; ok && len(b.Players) > 0 {
			return linhasDoBoard(v, b)
		}
	}
	return linhasDaMatilha(v, it)
}

func linhasDoBoard(v *stats.View, b store.MatchBoard) []linha {
	out := make([]linha, 0, len(b.Players))
	for _, p := range b.Players {
		// Quem está fora do ranking não vira destaque no aviso.
		if m := v.ByID[p.ID]; m != nil && m.Unranked {
			continue
		}
		out = append(out, linha{
			id: p.ID, nome: nomeCerto(v, p.ID, p.Name),
			kills: p.Kills, deaths: p.Deaths, assists: p.Assists,
			rounds: p.Rounds, damage: p.Damage, ace: p.Multi5k, rating: p.Rating,
		})
	}
	return out
}

func melhorQue(a, b linha, porRating bool) bool {
	if porRating {
		ar, br := math.Inf(-1), math.Inf(-1)
		if ratingOK(a.rating) {
			ar = *a.rating
		}
		if ratingOK(b.rating) {
			br = *b.rating
		}
		if ar != br {
			return ar > br
		}
	}
	if a.kills != b.kills {
		return a.kills > b.kills
	}
	return a.nome < b.nome
}

func melhorLinha(xs []linha) (linha, bool) {
	if len(xs) == 0 {
		return linha{}, false
	}
	porRating := false
	for _, x := range xs {
		if ratingOK(x.rating) {
			porRating = true
			break
		}
	}
	best := xs[0]
	for _, x := range xs[1:] {
		if melhorQue(x, best, porRating) {
			best = x
		}
	}
	return best, true
}

func (l linha) adr() (float64, bool) {
	if l.rounds <= 0 {
		return 0, false
	}
	return float64(l.damage) / float64(l.rounds), true
}

// textoDestaque é a linha do melhor e, se couber, uma coisa marcante de outra pessoa.
// Sem número: o K/D continua na linha de baixo.
func textoDestaque(v *stats.View, it stats.FeedItem) string {
	best, ok := melhorLinha(linhasDaPartida(v, it))
	if !ok {
		return ""
	}
	line := "O melhor do mapa foi <b>" + esc(best.nome) + "</b>."
	if extra := linhaExtra(linhasDaPartida(v, it), best); extra != "" {
		line += "\n" + extra
	}
	return line
}

func linhaExtra(xs []linha, best linha) string {
	if s, ok := outroAce(xs, best.id); ok {
		return "ACE de <b>" + esc(s.nome) + "</b>"
	}
	if s, ok := adrAlto(xs, best.id); ok {
		return "ADR alto de <b>" + esc(s.nome) + "</b>"
	}
	if s, ok := maisAssist(xs, best.id); ok {
		return "Mais assistências de <b>" + esc(s.nome) + "</b>"
	}
	return ""
}

func outroAce(xs []linha, bestID string) (linha, bool) {
	var got linha
	ok := false
	for _, x := range xs {
		if x.id == bestID || x.ace <= 0 {
			continue
		}
		if !ok || x.kills > got.kills || (x.kills == got.kills && x.nome < got.nome) {
			got, ok = x, true
		}
	}
	return got, ok
}

// adrAlto só entra quando o ADR de outra pessoa fica bem acima do resto.
func adrAlto(xs []linha, bestID string) (linha, bool) {
	type par struct {
		l linha
		v float64
	}
	var todos []par
	for _, x := range xs {
		if v, ok := x.adr(); ok {
			todos = append(todos, par{x, v})
		}
	}
	if len(todos) == 0 {
		return linha{}, false
	}
	lead := todos[0]
	for _, p := range todos[1:] {
		if p.v > lead.v || (p.v == lead.v && p.l.nome < lead.l.nome) {
			lead = p
		}
	}
	if lead.l.id == bestID {
		return linha{}, false
	}
	segundo := math.Inf(-1)
	for _, p := range todos {
		if p.l.id == lead.l.id {
			continue
		}
		if p.v > segundo {
			segundo = p.v
		}
	}
	if segundo == math.Inf(-1) {
		segundo = 0
	}
	if lead.v >= 80 && lead.v >= segundo+25 {
		return lead.l, true
	}
	return linha{}, false
}

func maisAssist(xs []linha, bestID string) (linha, bool) {
	if len(xs) == 0 {
		return linha{}, false
	}
	lead := xs[0]
	for _, x := range xs[1:] {
		if x.assists > lead.assists || (x.assists == lead.assists && x.nome < lead.nome) {
			lead = x
		}
	}
	if lead.id == bestID || lead.assists < 5 {
		return linha{}, false
	}
	segundo := 0
	for _, x := range xs {
		if x.id == lead.id {
			continue
		}
		if x.assists > segundo {
			segundo = x.assists
		}
	}
	if lead.assists >= segundo+3 {
		return lead, true
	}
	return linha{}, false
}

// PostarDupla monta o mesmo aviso da party para uma partida com exatamente 2 da matilha.
// Não marca como já anunciada: quem pediu quer ver agora. 1 e 3+ não passam por aqui.
func PostarDupla(v *stats.View, arg string, now time.Time, site string, cfg party.Config) (Event, string) {
	if v == nil {
		return Event{}, "Ainda tô buscando os dados no Leetify. Tenta de novo em um minuto."
	}
	it, msg := acharDupla(v, strings.TrimSpace(arg), now)
	if msg != "" {
		return Event{}, msg
	}
	e := Event{
		Key:  "party:" + it.MatchID + ":" + fmt.Sprint(it.MyScore),
		Text: partyText(v, it, site, cfg.Destaques),
		Prio: 2,
	}
	if p := v.ByID[it.Players[0].ID]; p != nil {
		e.Photo = p.AvatarFull
	}
	if it.MatchID != "" {
		e.URL = strings.TrimRight(site, "/") + "/partida/" + url.PathEscape(it.MatchID)
	}
	if c, ok := clipDaPartida(v, it); ok {
		marcarJogada(&e, c)
	}
	return e, ""
}

func marcarJogada(e *Event, c allstar.Clip) {
	e.Video = c.URL
	e.ClipID = c.ID
	e.ClipPlay = c.Play
	e.ClipTitle = allstar.CleanTitle(c.Title)
	e.ClipSteam = c.SteamID
}

func jogadaLegenda(who, title, raw, resultado string) string {
	if title == "" {
		title = "a jogada"
	}
	var b strings.Builder
	b.WriteString("Jogada da partida: ")
	b.WriteString(esc(title))
	if who != "" {
		b.WriteString("\n")
		b.WriteString(who)
		b.WriteString(" foi o alfa dessa.")
	}
	if resultado != "" {
		b.WriteString("\n")
		b.WriteString(resultado)
	}
	b.WriteString("\n")
	b.WriteString(esc(raw))
	return b.String()
}

func resultadoDaPartida(v *stats.View, match string) string {
	if v == nil || match == "" {
		return ""
	}
	var it *stats.FeedItem
	for i := range v.Feed {
		if v.Feed[i].MatchID == match {
			it = &v.Feed[i]
			break
		}
	}
	if it == nil {
		return ""
	}
	como := "jogou"
	switch it.Outcome {
	case "win":
		como = "ganhou"
	case "loss":
		como = "perdeu"
	case "tie":
		como = "empatou"
	}
	if it.Map == "" {
		return fmt.Sprintf("A matilha %s %d a %d.", como, it.MyScore, it.TheirScore)
	}
	return fmt.Sprintf("A matilha %s %d a %d na %s.", como, it.MyScore, it.TheirScore, esc(web.MapName(it.Map)))
}

func clipsDoView(v *stats.View) []allstar.Clip {
	if v == nil {
		return nil
	}
	var out []allstar.Clip
	seen := map[string]bool{}
	add := func(c allstar.Clip) {
		if c.ID == "" || c.URL == "" || seen[c.ID] {
			return
		}
		// A jogada de quem está fora do ranking não responde o aviso da partida.
		if p := v.ByID[c.SteamID]; p != nil && p.Unranked {
			return
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	for _, c := range v.Clips {
		add(c)
	}
	if v.Week != nil {
		add(v.Week.Clip)
		for _, c := range v.Week.Latest {
			add(c)
		}
	}
	return out
}

func jogadorNaPartida(it stats.FeedItem, id string) bool {
	for _, p := range it.Players {
		if p.ID == id {
			return true
		}
	}
	return false
}

// clipDaPartida escolhe a melhor jogada daquela partida.
// Primeiro o clipe já marcado com o id. Senão, a hora que o Allstar manda.
// Sem isso, o clipe feito depois do jogo, da pessoa que jogou, cola na partida mais recente dela.
func clipDaPartida(v *stats.View, it stats.FeedItem) (allstar.Clip, bool) {
	var best *allstar.Clip
	melhor := func(c allstar.Clip) {
		if !allstarVideo(c.URL) {
			return
		}
		if best == nil || c.Play > best.Play || (c.Play == best.Play && c.CreatedAt.Before(best.CreatedAt)) ||
			(c.Play == best.Play && c.CreatedAt.Equal(best.CreatedAt) && c.ID < best.ID) {
			cp := c
			best = &cp
		}
	}
	for _, c := range clipsDoView(v) {
		if it.MatchID != "" && c.Match == it.MatchID {
			melhor(c)
			continue
		}
		if c.Match != "" || !jogadorNaPartida(it, c.SteamID) || !clipNoHorario(v, it, c) {
			continue
		}
		melhor(c)
	}
	if best == nil {
		return allstar.Clip{}, false
	}
	return *best, true
}

func clipNoHorario(v *stats.View, it stats.FeedItem, c allstar.Clip) bool {
	if it.At.IsZero() || !allstar.Fits(c, it.Map, it.At, it.MyScore+it.TheirScore) {
		return false
	}
	if !c.PlayedAt.IsZero() {
		d := c.PlayedAt.Sub(it.At)
		if d < 0 {
			d = -d
		}
		if d <= 3*time.Minute {
			return true
		}
		// O Allstar manda a hora da jogada bem depois do fim que o Leetify grava.
		// Aí vale a hora em que o clipe foi criado, e a partida mais recente da pessoa.
	}
	if c.CreatedAt.IsZero() {
		return false
	}
	espera := c.CreatedAt.Sub(it.At)
	if espera < 0 || espera > 8*time.Hour {
		return false
	}
	var quando time.Time
	id := ""
	for _, o := range v.Feed {
		if !jogadorNaPartida(o, c.SteamID) || o.At.After(c.CreatedAt) {
			continue
		}
		if id == "" || o.At.After(quando) {
			quando, id = o.At, o.MatchID
		}
	}
	return id == it.MatchID
}

func acharDupla(v *stats.View, arg string, now time.Time) (stats.FeedItem, string) {
	if arg == "" {
		for _, it := range v.Feed {
			if now.Sub(it.At) > eventWindow {
				break
			}
			if len(it.Players) == 2 {
				return it, ""
			}
		}
		return stats.FeedItem{}, "Não vi dupla nas últimas 24 horas. Se tiver o id, manda /postar e o id."
	}
	for _, it := range v.Feed {
		if it.MatchID != arg {
			continue
		}
		switch len(it.Players) {
		case 2:
			return it, ""
		case 1:
			return stats.FeedItem{}, "Uma pessoa só não é dupla, então eu não posto."
		default:
			if len(it.Players) >= 3 {
				return stats.FeedItem{}, "Com 3 ou mais eu posto sozinho quando a partida fecha."
			}
		}
	}
	return stats.FeedItem{}, "Não achei essa partida no histórico da matilha."
}
