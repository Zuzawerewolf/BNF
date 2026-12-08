package stats

import (
	"cmp"
	"slices"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/store"
)

// WeekHours são as horas de CS2 numa semana, para o gráfico do perfil.
type WeekHours struct {
	From  time.Time
	Hours float64
	// H é a altura da barra em porcentagem da maior semana.
	H float64
}

// BannedOpp é alguém que jogou contra a matilha e levou ban depois da partida.
type BannedOpp struct {
	ID       string
	Name     string
	VAC      int
	Game     int
	BannedAt time.Time
	Match    store.PlayerMatch
	// With são os nomes da matilha que estavam naquela partida.
	With []string
}

// Live diz se o ban apareceu há pouco, para a bot avisar só do que é novo.
func (b BannedOpp) Live(now time.Time) bool { return now.Sub(b.BannedAt) <= 8*24*time.Hour }

var brt = time.FixedZone("BRT", -3*60*60)

// weekHours monta as últimas 8 semanas a partir dos minutos totais de cada dia.
// Semana sem dia anterior guardado fica de fora. Devolve também as horas dos últimos 7 dias.
func weekHours(days []store.DayMinutes, now time.Time) ([]WeekHours, *float64) {
	if len(days) < 2 {
		return nil, nil
	}
	at := func(t time.Time) (int, bool) {
		key := t.In(brt).Format("2006-01-02")
		best, ok := 0, false
		for _, d := range days {
			if d.Day <= key {
				best, ok = d.Min, true
			}
		}
		return best, ok
	}
	today := now.In(brt)
	var last7 *float64
	if a, ok := at(today); ok {
		if b, ok := at(today.AddDate(0, 0, -7)); ok && a >= b {
			h := float64(a-b) / 60
			last7 = &h
		}
	}
	var out []WeekHours
	for w := 7; w >= 0; w-- {
		end := today.AddDate(0, 0, -7*w)
		start := end.AddDate(0, 0, -7)
		a, okA := at(end)
		b, okB := at(start)
		if !okA || !okB || a < b {
			continue
		}
		out = append(out, WeekHours{From: start, Hours: float64(a-b) / 60})
	}
	top := 0.0
	for _, w := range out {
		top = max(top, w.Hours)
	}
	for i := range out {
		if top > 0 {
			out[i].H = 100 * out[i].Hours / top
		}
	}
	return out, last7
}

// buildBannedOpps junta os adversários que levaram ban depois de jogar contra a matilha.
func buildBannedOpps(v *View, s *store.Snapshot) []BannedOpp {
	if len(s.OppBans) == 0 {
		return nil
	}
	found := map[string]*BannedOpp{}
	for _, p := range v.Players {
		for _, m := range p.Matches {
			for _, o := range m.Opp {
				ob, ok := s.OppBans[o.ID]
				if !ok || ob.BannedAt.Before(m.FinishedAt.Add(-24*time.Hour)) {
					continue
				}
				b := found[o.ID]
				if b == nil || m.FinishedAt.After(b.Match.FinishedAt) {
					b = &BannedOpp{ID: o.ID, Name: o.Name, VAC: ob.VAC, Game: ob.Game, BannedAt: ob.BannedAt, Match: m}
					if b.Name == "" {
						b.Name = ob.Name
					}
					found[o.ID] = b
				}
			}
		}
	}
	var out []BannedOpp
	for _, b := range found {
		for _, p := range v.Players {
			for _, m := range p.Matches {
				if m.ID == b.Match.ID && !slices.Contains(b.With, p.Name) {
					b.With = append(b.With, p.Name)
				}
			}
		}
		out = append(out, *b)
	}
	slices.SortFunc(out, func(a, b BannedOpp) int { return cmp.Or(b.BannedAt.Compare(a.BannedAt), cmp.Compare(a.ID, b.ID)) })
	return out
}

// hltv1 é o HLTV Rating 1.0, que tem fórmula pública, somando as partidas recentes.
// O 2.0 usa KAST e impacto com pesos que a HLTV não publica, então fica de fora.
func hltv1(ms []store.PlayerMatch) (rating, adr *float64) {
	const avgKPR, avgSPR, avgRMK = 0.679, 0.317, 1.277
	var kills, deaths, rounds, dmg, mk int
	n := 0
	for _, m := range ms {
		if m.Rounds <= 0 {
			continue
		}
		n++
		kills += m.Kills
		deaths += m.Deaths
		rounds += m.Rounds
		dmg += m.Damage
		mk += m.Multi1k + 4*m.Multi2k + 9*m.Multi3k + 16*m.Multi4k + 25*m.Multi5k
	}
	if n < 5 || rounds == 0 {
		return nil, nil
	}
	r := float64(rounds)
	kr := float64(kills) / r / avgKPR
	sr := float64(rounds-deaths) / r / avgSPR
	mr := float64(mk) / r / avgRMK
	h := (kr + 0.7*sr + mr) / 2.7
	a := float64(dmg) / r
	return &h, &a
}
