package stats

import (
	"math"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
)

// Nota do Grupo: métrica do BNF, não do Leetify.
// Leetify Rating e Premier usam escalas diferentes, então cada um vira 0–100
// pelo menor e pelo maior valor da matilha. Os pesos são relativos (3 e 3):
// a conta divide pelo total dos componentes que o jogador tem.
// O HLTV Rating ficaria com peso 1, mas a API pública não envia esse número
// e a fórmula oficial não é aberta. Não entra na conta.

type ScoreComponent struct {
	ID     string
	Label  string
	Field  string
	Weight float64
	Get    func(*leetify.Profile) *float64
}

const LowDataMatches = 10

var ScoreComponents = []ScoreComponent{
	{"leetify", "Leetify Rating", "ranks.leetify", 3, func(p *leetify.Profile) *float64 { return p.Ranks.Leetify }},
	{"premier", "Premier", "ranks.premier", 3, func(p *leetify.Profile) *float64 { return p.Ranks.Premier }},
}

type ComponentScore struct {
	ID           string
	Label        string
	Field        string
	Raw          *float64
	Normalized   *float64
	Weight       float64
	Contribution float64
}

type Score struct {
	Value      *float64
	LowData    bool
	Components []ComponentScore
}

func ok(v *float64) bool { return v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) }

func ComputeScores(profiles map[string]*leetify.Profile) map[string]*Score {
	type rng struct{ min, max float64 }
	ranges := make([]rng, len(ScoreComponents))
	for i, c := range ScoreComponents {
		r := rng{math.Inf(1), math.Inf(-1)}
		for _, p := range profiles {
			if v := c.Get(p); ok(v) {
				r.min, r.max = math.Min(r.min, *v), math.Max(r.max, *v)
			}
		}
		ranges[i] = r
	}
	out := make(map[string]*Score, len(profiles))
	for id, p := range profiles {
		s := &Score{LowData: p.TotalMatches < LowDataMatches}
		total := 0.0
		for i, c := range ScoreComponents {
			cs := ComponentScore{ID: c.ID, Label: c.Label, Field: c.Field}
			if v := c.Get(p); ok(v) {
				raw := *v
				n := 50.0
				if ranges[i].max > ranges[i].min {
					n = (raw - ranges[i].min) / (ranges[i].max - ranges[i].min) * 100
				}
				cs.Raw, cs.Normalized = &raw, &n
				total += c.Weight
			}
			s.Components = append(s.Components, cs)
		}
		if total > 0 {
			sum := 0.0
			for i := range s.Components {
				cs := &s.Components[i]
				if cs.Normalized != nil {
					cs.Weight = ScoreComponents[i].Weight / total
					cs.Contribution = *cs.Normalized * cs.Weight
					sum += cs.Contribution
				}
			}
			v := math.Round(sum*10) / 10
			s.Value = &v
		}
		out[id] = s
	}
	return out
}
