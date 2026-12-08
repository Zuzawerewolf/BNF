package web

import (
	"time"

	"cmp"
	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"slices"

	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// matchSide é um time numa partida: placar visto daquele lado e quem jogou.
type matchSide struct {
	Title      string
	Outcome    string
	MyScore    int
	TheirScore int
	Rows       []matchLine
}

// matchLine é a linha de alguém na partida. Name é o nome da matilha quando a pessoa
// está no grupo; senão, o nome que veio na partida. Não usamos o nome atual da Steam.
type matchLine struct {
	P      *stats.Player
	ID     string
	Name   string
	Banned bool
	M      store.PlayerMatch
	ADR    float64
	HS     float64
}

// matchOpp é um adversário, com a marca de ban quando levou depois.
type matchOpp struct {
	ID     string
	Name   string
	Banned bool
	Friend *stats.Player
}

// matchView é a página /partida/<id>.
type matchView struct {
	ID    string
	First store.PlayerMatch
	Sides []matchSide
	Opps  []matchOpp
	OT    bool
	Full  bool
}

// buildMatch junta o que a matilha tem de uma partida. Sem ninguém, devolve nil.
// Quando a partida completa já foi lida, os dois times entram na mesma tabela.
func buildMatch(v *stats.View, id string) *matchView {
	if b, ok := v.Boards[id]; ok && len(b.Players) > 0 {
		if mv := buildMatchBoard(v, b); mv != nil {
			return mv
		}
	}
	mv := &matchView{ID: id}
	sides := map[[2]int]*matchSide{}
	var opps []store.Opp
	for _, p := range append(slices.Clone(v.Players), v.Companions...) {
		for _, m := range p.Matches {
			if m.ID != id {
				continue
			}
			k := [2]int{m.MyScore, m.TheirScore}
			s := sides[k]
			if s == nil {
				s = &matchSide{Outcome: m.Outcome, MyScore: m.MyScore, TheirScore: m.TheirScore}
				sides[k] = s
			}
			l := matchLine{P: p, ID: p.ID, Name: p.Name, M: m}
			if m.Rounds > 0 {
				l.ADR = float64(m.Damage) / float64(m.Rounds)
			}
			if m.Kills > 0 {
				l.HS = 100 * float64(m.HSKills) / float64(m.Kills)
			}
			s.Rows = append(s.Rows, l)
			if mv.First.ID == "" {
				mv.First = m
				opps = m.Opp
			}
		}
	}
	if len(sides) == 0 {
		return nil
	}
	for _, s := range sides {
		slices.SortFunc(s.Rows, func(a, b matchLine) int { return cmp.Compare(b.M.Kills, a.M.Kills) })
		mv.Sides = append(mv.Sides, *s)
	}
	slices.SortFunc(mv.Sides, func(a, b matchSide) int { return cmp.Compare(b.MyScore, a.MyScore) })
	banned := map[string]bool{}
	for _, b := range v.Banned {
		banned[b.ID] = true
	}
	for _, o := range opps {
		mv.Opps = append(mv.Opps, matchOpp{ID: o.ID, Name: o.Name, Banned: banned[o.ID], Friend: v.ByID[o.ID]})
	}
	mv.OT = mv.First.MyScore+mv.First.TheirScore > 24
	return mv
}

// buildMatchBoard monta os dois times. O nome da matilha vence o nome da partida,
// que costuma ser o da Steam.
func buildMatchBoard(v *stats.View, b store.MatchBoard) *matchView {
	if len(b.Players) == 0 {
		return nil
	}
	banned := map[string]bool{}
	for _, ban := range v.Banned {
		banned[ban.ID] = true
	}
	scoreOf := map[int]int{}
	for _, s := range b.Scores {
		scoreOf[s.Team] = s.Score
	}
	sides := map[int]*matchSide{}
	var order []int
	for _, pl := range b.Players {
		s := sides[pl.Team]
		if s == nil {
			s = &matchSide{MyScore: scoreOf[pl.Team]}
			sides[pl.Team] = s
			order = append(order, pl.Team)
		}
		known := v.ByID[pl.ID]
		name := pl.Name
		if known != nil && known.Name != "" {
			name = known.Name
		}
		l := matchLine{P: known, ID: pl.ID, Name: name, Banned: banned[pl.ID] && known == nil, M: store.PlayerMatch{
			Kills: pl.Kills, Deaths: pl.Deaths, Assists: pl.Assists, HSKills: pl.HSKills,
			Rounds: pl.Rounds, Damage: pl.Damage, Multi3k: pl.Multi3k, Multi4k: pl.Multi4k, Multi5k: pl.Multi5k,
			Rating: pl.Rating,
		}}
		if pl.Rounds > 0 {
			l.ADR = float64(pl.Damage) / float64(pl.Rounds)
		}
		if pl.Kills > 0 {
			l.HS = 100 * float64(pl.HSKills) / float64(pl.Kills)
		}
		s.Rows = append(s.Rows, l)
	}
	mv := &matchView{ID: b.ID, Full: true, OT: false}
	for _, team := range order {
		s := sides[team]
		other := 0
		for t, sc := range scoreOf {
			if t != team {
				other = sc
			}
		}
		s.TheirScore = other
		switch {
		case s.MyScore > s.TheirScore:
			s.Outcome = "win"
		case s.MyScore < s.TheirScore:
			s.Outcome = "loss"
		default:
			s.Outcome = "tie"
		}
		slices.SortFunc(s.Rows, func(a, b matchLine) int { return cmp.Compare(b.M.Kills, a.M.Kills) })
		mv.Sides = append(mv.Sides, *s)
	}
	ours := 0
	best := -1
	for i, s := range mv.Sides {
		n := 0
		for _, row := range s.Rows {
			if row.P != nil && !row.P.Guest {
				n++
			}
		}
		if n > best {
			best, ours = n, i
		}
	}
	if ours > 0 {
		mv.Sides[0], mv.Sides[ours] = mv.Sides[ours], mv.Sides[0]
	}
	if len(mv.Sides) > 0 {
		mv.Sides[0].Title = "A matilha"
	}
	if len(mv.Sides) > 1 {
		mv.Sides[1].Title = "Do outro lado"
	}
	first := mv.Sides[0]
	mv.First = store.PlayerMatch{ID: b.ID, Map: b.Map, DataSource: b.DataSource, FinishedAt: b.FinishedAt,
		Outcome: first.Outcome, MyScore: first.MyScore, TheirScore: first.TheirScore}
	mv.OT = first.MyScore+first.TheirScore > 24
	return mv
}

// weekClips escolhe os melhores clips dos últimos 7 dias: o clip da semana na frente,
// depois os outros pela nota da jogada. Se a semana tiver menos de n, completa com os
// mais recentes.
func weekClips(v *stats.View, now time.Time, n int) []allstar.Clip {
	var week, rest []allstar.Clip
	for _, c := range v.Clips {
		if !c.CreatedAt.IsZero() && now.Sub(c.CreatedAt) <= 7*24*time.Hour {
			week = append(week, c)
		} else {
			rest = append(rest, c)
		}
	}
	featured := ""
	if v.Week != nil {
		featured = v.Week.Clip.ID
	}
	slices.SortStableFunc(week, func(a, b allstar.Clip) int {
		if (a.ID == featured) != (b.ID == featured) {
			if a.ID == featured {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Play, a.Play)
	})
	slices.SortStableFunc(rest, func(a, b allstar.Clip) int { return b.CreatedAt.Compare(a.CreatedAt) })
	out := append(week, rest...)
	return out[:min(n, len(out))]
}
