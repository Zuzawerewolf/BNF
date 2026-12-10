package stats

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/faceit"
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
	// Faceit é o CS2 do pro na FACEIT; é o único número de quem não tem Leetify.
	Faceit *faceit.Player
}

// HasNote diz se o pro tem nota (perfil público no Leetify).
func (p *ProView) HasNote() bool { return p.P != nil && p.P.ScoreValue() != nil }

// ProLike é o pro de estilo mais parecido com alguém da matilha.
type ProLike struct {
	Pro *ProView
	// Gap é a nota do pro menos a da pessoa.
	Gap *float64
}

// NearGap é até quantos pontos de diferença alguém aparece no comparativo da aba Pro.
const NearGap = 15.0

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
		pv := &ProView{Pro: pr, P: &Player{ID: pr.Steam, Name: pr.Nick, Guest: true}}
		if f, ok := s.ProsFaceit[pr.Steam]; ok && f.ID != "" && f.Fresh(now) {
			pv.Faceit = &f
		}
		if e := s.Pros[pr.Steam]; e != nil && e.Status == leetify.StatusOK && e.Profile != nil {
			pl := pv.P
			pl.Profile, pl.Matches, pl.Status = e.Profile, e.Matches, leetify.StatusOK
			derive(pl, now)
			// Pro não joga Premier: sem a punição de quem está sem Premier, senão todo pro
			// perderia 30 pontos por um motivo que não tem a ver com o jogo dele. Também sem o
			// Elo 700 de quem não tem FACEIT e sem o bônus de "melhor que a média", que é da matilha.
			pl.Score = scoreOne(pl, false, 0)
			pl.HLTV1, pl.ADR = hltv1(pl.Matches)
		}
		out = append(out, pv)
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
	// A matilha entra com a nota sem os ajustes da BNF 1.2 (PreScore): a do pro não tem bônus nem
	// punição, e a comparação é "a mesma conta".
	gapOf := func(pro *ProView, p *Player) *float64 {
		if a, b := pro.P.ScoreValue(), p.PreScore(); a != nil && b != nil {
			g := *a - *b
			return &g
		}
		return nil
	}
	for _, m := range mates {
		awp := m.f[5] < awpLine
		type cand struct {
			r *row
			d float64
		}
		var cs []cand
		for i := range rows {
			if rows[i].pro.AWP == awp {
				cs = append(cs, cand{&rows[i], dist(m.f, rows[i].f)})
			}
		}
		slices.SortFunc(cs, func(a, b cand) int { return cmp.Compare(a.d, b.d) })
		for _, c := range cs[:min(3, len(cs))] {
			m.mate.ProLikes = append(m.mate.ProLikes, ProLike{Pro: c.r.pro, Gap: gapOf(c.r.pro, m.mate)})
		}
		if len(m.mate.ProLikes) > 0 {
			m.mate.LikePro = &m.mate.ProLikes[0]
		}
		m.mate.AWPStyle = awp
	}
	// Nível: o pro com nota logo acima da pessoa, qualquer estilo.
	for _, p := range v.Available() {
		mine := p.PreScore()
		if mine == nil {
			continue
		}
		var near *ProView
		above := true
		for _, pv := range out {
			ps := pv.P.ScoreValue()
			if ps == nil {
				continue
			}
			if *ps >= *mine {
				above = false
				if near == nil || *ps < *near.P.ScoreValue() {
					near = pv
				}
			}
		}
		p.AbovePros = above && len(rows) > 0
		if near != nil {
			p.NearPro = &ProLike{Pro: near, Gap: gapOf(near, p)}
		}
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
