package web

import (
	"time"

	"cmp"
	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"slices"

	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// matchSide é um time da matilha numa partida: placar visto daquele lado e quem jogou.
type matchSide struct {
	Outcome    string
	MyScore    int
	TheirScore int
	Rows       []matchLine
}

// matchLine é a linha de alguém da matilha na partida.
type matchLine struct {
	P   *stats.Player
	M   store.PlayerMatch
	ADR float64
	HS  float64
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
}

// buildMatch junta o que a matilha tem de uma partida. Sem ninguém, devolve nil.
func buildMatch(v *stats.View, id string) *matchView {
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
			l := matchLine{P: p, M: m}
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
