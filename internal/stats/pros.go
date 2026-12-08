package stats

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/pros"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// ProView é um pro brasileiro com a nota calculada pela mesma régua da matilha.
type ProView struct {
	pros.Pro
	P *Player
	// SPK é tiros por kill nas partidas recentes; HS é a porcentagem de kills na cabeça.
	SPK, HS float64
	// AWP diz que o estilo é de AWP: bem menos tiros por kill que o resto.
	AWP bool
}

// ProLike é o pro de estilo mais parecido com alguém da matilha.
type ProLike struct {
	Pro *ProView
	// Gap é a nota do pro menos a da pessoa.
	Gap *float64
}

// style são os números que descrevem o jeito de jogar, na mesma ordem para todo mundo.
func style(p *Player) ([]float64, float64, float64, bool) {
	if p.Profile == nil {
		return nil, 0, 0, false
	}
	r := p.Profile.Rating
	var shots, kills, hs int
	for _, m := range p.Matches {
		if m.Shots > 0 {
			shots += m.Shots
			kills += m.Kills
			hs += m.HSKills
		}
	}
	if kills < 50 || r.Aim == nil || r.Positioning == nil || r.Utility == nil || r.Clutch == nil || r.Opening == nil {
		return nil, 0, 0, false
	}
	spk := float64(shots) / float64(kills)
	hsp := 100 * float64(hs) / float64(kills)
	return []float64{*r.Aim, *r.Positioning, *r.Utility, *r.Clutch * 100, *r.Opening * 100, spk, hsp}, spk, hsp, true
}

// Peso de cada número na comparação: tiros por kill e HS% contam mais, porque são o
// que separa AWP de rifle.
var styleWeight = []float64{1, 1, 1, 0.6, 0.8, 2, 1.5}

// buildPros calcula a nota dos pros e liga cada um da matilha ao pro mais parecido.
func buildPros(v *View, s *store.Snapshot, now time.Time) []*ProView {
	var out []*ProView
	for _, pr := range s.ProList {
		e := s.Pros[pr.Steam]
		if e == nil || e.Status != leetify.StatusOK || e.Profile == nil {
			continue
		}
		pl := &Player{ID: pr.Steam, Name: pr.Nick, Profile: e.Profile, Matches: e.Matches, Status: leetify.StatusOK, Guest: true}
		derive(pl, now)
		// Pro não joga Premier: sem a punição de quem está sem Premier, senão todo pro
		// perderia 30 pontos por um motivo que não tem a ver com o jogo dele.
		pl.Score = scoreOne(pl, false)
		pl.HLTV1, pl.ADR = hltv1(pl.Matches)
		out = append(out, &ProView{Pro: pr, P: pl})
	}
	if len(out) == 0 {
		return nil
	}
	type row struct {
		f    []float64
		pro  *ProView
		mate *Player
	}
	var rows []row
	var spks []float64
	for _, pv := range out {
		if f, spk, hs, ok := style(pv.P); ok {
			pv.SPK, pv.HS = spk, hs
			spks = append(spks, spk)
			rows = append(rows, row{f: f, pro: pv})
		}
	}
	var mates []row
	for _, p := range v.Available() {
		if f, _, _, ok := style(p); ok {
			mates = append(mates, row{f: f, mate: p})
		}
	}
	if len(spks) == 0 {
		return out
	}
	// AWP: tiros por kill bem abaixo da mediana dos pros. A mesma régua vale para a matilha.
	slices.Sort(spks)
	awpLine := 0.75 * spks[len(spks)/2]
	for _, r := range rows {
		r.pro.AWP = r.pro.SPK < awpLine
	}
	// Normaliza cada número pela média e desvio de todo mundo junto.
	all := append(slices.Clone(rows), mates...)
	n := len(styleWeight)
	mean, sd := make([]float64, n), make([]float64, n)
	for _, r := range all {
		for i := range n {
			mean[i] += r.f[i]
		}
	}
	for i := range n {
		mean[i] /= float64(len(all))
	}
	for _, r := range all {
		for i := range n {
			sd[i] += (r.f[i] - mean[i]) * (r.f[i] - mean[i])
		}
	}
	for i := range n {
		sd[i] = math.Sqrt(sd[i] / float64(len(all)))
		if sd[i] == 0 {
			sd[i] = 1
		}
	}
	dist := func(a, b []float64) float64 {
		d := 0.0
		for i := range n {
			x := (a[i] - b[i]) / sd[i]
			d += styleWeight[i] * x * x
		}
		return d
	}
	for _, m := range mates {
		awp := m.f[5] < awpLine
		var best *row
		bestD := math.Inf(1)
		for i := range rows {
			if rows[i].pro.AWP != awp {
				continue
			}
			if d := dist(m.f, rows[i].f); d < bestD {
				best, bestD = &rows[i], d
			}
		}
		if best == nil {
			continue
		}
		like := &ProLike{Pro: best.pro}
		if a, b := best.pro.P.ScoreValue(), m.mate.ScoreValue(); a != nil && b != nil {
			g := *a - *b
			like.Gap = &g
		}
		m.mate.LikePro = like
		m.mate.AWPStyle = awp
	}
	slices.SortStableFunc(out, func(a, b *ProView) int {
		return cmp.Or(cmp.Compare(a.Rank, b.Rank), cmp.Compare(score(b.P), score(a.P)))
	})
	return out
}

func score(p *Player) float64 {
	if v := p.ScoreValue(); v != nil {
		return *v
	}
	return -1
}
