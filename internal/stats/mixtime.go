package stats

import (
	"cmp"
	"slices"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/store"
)

// Sugerir horário pro mix. É uma estimativa nossa a partir do horário das
// partidas recentes de cada um, não uma agenda: ninguém marcou nada.
//
// Como conta:
//   - Início da partida = fim - 2 min por round (40 min se a partida não tem rounds),
//     em horário de Brasília; a janela é a hora cheia em que ela começou (21h50 cai nas 21h).
//   - Olha as últimas MixLookback semanas. Semana ativa é a que tem pelo menos uma partida.
//   - Uma partida vale para a hora em que começou e para a hora antes e a depois (±1 h).
//   - A chance de alguém numa janela (dia da semana × hora) é a fatia das suas
//     semanas ativas com partida nessa janela. Com MixThreshold ou mais, a pessoa é provável.
//   - A semana de agora só conta para as janelas que já começaram: segunda de manhã,
//     a quarta à noite desta semana ainda não aconteceu e não pesa contra ninguém.
//   - Fica de fora quem é convidado ou teve menos de MixMinWeeks semanas ativas.
//     Partidas marcadas como "tinha cheater" já não estão em Matches.
const (
	MixLookback  = 8
	MixMinWeeks  = 2
	MixThreshold = 0.5
	// MixFull é quanta gente fecha um 5x5.
	MixFull = 10
	// mixGap é a distância mínima entre duas sugestões, para não sair 21h, 22h e 23h do mesmo dia.
	mixGap = 3 * time.Hour
)

// MixSlot é uma janela sugerida: a hora de começar e quem costuma estar jogando.
type MixSlot struct {
	At      time.Time // início, em horário de Brasília
	Players []MixLikely
	Missing int // quantos faltam para MixFull; 0 quando fecha
}

// MixLikely é alguém provável numa janela, com a chance de 0 a 1.
type MixLikely struct {
	P      *Player
	Chance float64
}

// matchStart estima quando a partida começou, em horário de Brasília.
func matchStart(m store.PlayerMatch) time.Time {
	d := 40 * time.Minute
	if m.Rounds > 0 {
		d = time.Duration(m.Rounds) * 2 * time.Minute
	}
	return m.FinishedAt.Add(-d).In(brtZone)
}

// window é dia da semana (0 = segunda) × hora.
type window struct{ day, hour int }

func windowOf(t time.Time) window {
	t = t.In(brtZone)
	return window{(int(t.Weekday()) + 6) % 7, t.Hour()}
}

// weekOf numera a semana (segunda a domingo) do dia em Brasília.
func weekOf(t time.Time) int {
	y, m, d := t.In(brtZone).Date()
	days := time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400
	return int((days + 3) / 7) // 01/01/1970 foi quinta
}

// chances diz, para uma pessoa, a chance de estar jogando em cada janela.
// Volta nil se ela não tem semanas ativas o bastante.
func chances(p *Player, now time.Time) map[window]float64 {
	from := now.AddDate(0, 0, -7*MixLookback)
	cur := weekOf(now)
	// started diz se a janela desta semana já começou.
	n := now.In(brtZone)
	monday := time.Date(n.Year(), n.Month(), n.Day()-(int(n.Weekday())+6)%7, 0, 0, 0, 0, brtZone)
	started := func(w window) bool {
		return !monday.AddDate(0, 0, w.day).Add(time.Duration(w.hour) * time.Hour).After(now)
	}
	active := map[int]bool{}
	hits := map[window]map[int]bool{}
	for _, m := range p.Matches {
		start := matchStart(m)
		if start.Before(from) || !start.Before(now) {
			continue
		}
		for _, d := range []time.Duration{-time.Hour, 0, time.Hour} {
			t := start.Add(d)
			if t.Truncate(time.Hour).After(now) {
				continue // a hora depois ainda não chegou
			}
			// A semana é a da janela, para a conta de cima e a de baixo baterem.
			w, wk := windowOf(t), weekOf(t)
			active[wk] = true
			if hits[w] == nil {
				hits[w] = map[int]bool{}
			}
			hits[w][wk] = true
		}
	}
	if len(active) < MixMinWeeks {
		return nil
	}
	out := make(map[window]float64, len(hits))
	for w, weeks := range hits {
		total := len(active)
		if active[cur] && !started(w) {
			total--
		}
		out[w] = float64(len(weeks)) / float64(total)
	}
	return out
}

// MixTimes sugere até três horários nos próximos 7 dias para um mix, os que
// juntam mais gente provável. Quando nenhum fecha MixFull, vêm os melhores mesmo
// assim, com quantos faltam. Empate na contagem vai para a maior soma de chances
// e depois para o mais cedo.
func MixTimes(v *View, now time.Time) []MixSlot {
	if v == nil {
		return nil
	}
	type person struct {
		p  *Player
		ch map[window]float64
	}
	var people []person
	for _, p := range v.Players {
		// Convidado e quem está fora do ranking não entram na sugestão de horário.
		if p.Guest || p.Unranked {
			continue
		}
		if ch := chances(p, now); ch != nil {
			people = append(people, person{p, ch})
		}
	}
	type cand struct {
		slot MixSlot
		sum  float64
	}
	var cands []cand
	first := now.In(brtZone).Truncate(time.Hour).Add(time.Hour)
	for i := range 7 * 24 {
		at := first.Add(time.Duration(i) * time.Hour)
		w := windowOf(at)
		c := cand{slot: MixSlot{At: at}}
		for _, pp := range people {
			if ch := pp.ch[w]; ch >= MixThreshold {
				c.slot.Players = append(c.slot.Players, MixLikely{pp.p, ch})
				c.sum += ch
			}
		}
		if len(c.slot.Players) == 0 {
			continue
		}
		slices.SortStableFunc(c.slot.Players, func(a, b MixLikely) int {
			return cmp.Or(cmp.Compare(b.Chance, a.Chance), cmp.Compare(a.P.Name, b.P.Name))
		})
		c.slot.Missing = max(0, MixFull-len(c.slot.Players))
		cands = append(cands, c)
	}
	slices.SortStableFunc(cands, func(a, b cand) int {
		return cmp.Or(cmp.Compare(len(b.slot.Players), len(a.slot.Players)), cmp.Compare(b.sum, a.sum), a.slot.At.Compare(b.slot.At))
	})
	var out []MixSlot
	for _, c := range cands {
		near := slices.ContainsFunc(out, func(s MixSlot) bool {
			d := c.slot.At.Sub(s.At)
			return d < mixGap && d > -mixGap
		})
		if near {
			continue
		}
		out = append(out, c.slot)
		if len(out) == 3 {
			break
		}
	}
	return out
}
