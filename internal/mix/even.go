package mix

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"math/bits"
	mrand "math/rand/v2"
	"slices"
	"strings"
	"time"
)

// Jeitos de montar os times, guardados em Mix.How.
const (
	HowDraw  = "sorteio"
	HowDraft = "capitaes"
	HowEven  = "equilibrado"
)

// ErrEven é quando o Equilibrar daria os mesmos times que já estão aí.
var ErrEven = errors.New("os times já estão equilibrados")

// Equalize fecha a lista e monta os times com a menor diferença de nota que der.
// Não tem sorte no meio: apertar de novo com a mesma lista dá os mesmos times.
// O resto segue o sorteio: reserva, chave e veto automático. Se a divisão sair
// igual à que já está valendo, nada muda (nem o veto) e volta ErrEven.
func (m *Mix) Equalize(now time.Time) error {
	k, per := Shape(len(m.Players), m.Size)
	var teams []Team
	if k >= 2 {
		teams = even(slices.Clone(m.Players[:k*per]), k)
	}
	if m.State == StateClosed && !m.anyPlayed() && samePartition(teams, m.Teams) {
		return ErrEven
	}
	return m.form(now, HowEven, func([]Player, int) []Team { return teams })
}

// samePartition diz se as duas listas de times têm a mesma divisão de gente,
// em qualquer ordem de time e de jogador.
func samePartition(a, b []Team) bool {
	key := func(ts []Team) []string {
		var out []string
		for _, t := range ts {
			var ps []string
			for _, p := range t.Players {
				ps = append(ps, fmt.Sprintf("%s\x00%s\x00%d", p.Name, p.Steam, p.TG))
			}
			slices.Sort(ps)
			out = append(out, strings.Join(ps, "\x01"))
		}
		slices.Sort(out)
		return out
	}
	return len(a) > 0 && slices.Equal(key(a), key(b))
}

// Spread é a diferença entre a maior e a menor média de nota dos times.
func (m Mix) Spread() float64 {
	if len(m.Teams) < 2 {
		return 0
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, t := range m.Teams {
		r := t.Rating()
		lo, hi = min(lo, r), max(hi, r)
	}
	return hi - lo
}

// exhaustiveMax é até quantas divisões o Equilibrar testa uma por uma.
// Cobre 2 times de qualquer tamanho, 3x5 (126 mil) e 4x4 (2,6 milhões).
const exhaustiveMax = 3_000_000

// even divide em k times do jeito mais equilibrado. Quando as divisões cabem em
// exhaustiveMax, testa todas; senão (só o 4x5), parte de vários começos fixos e
// troca jogadores até não melhorar mais, ficando com o melhor resultado.
func even(ps []Player, k int) []Team {
	var teams []Team
	if partitions(len(ps), k) <= exhaustiveMax {
		teams = exhaustive(ps, k)
	} else {
		teams = resplit(greedy(ps, k))
		for seed := range uint64(64) {
			if alt := resplit(balance(ps, k, mrand.New(mrand.NewPCG(seed, 0)))); better(alt, teams) {
				teams = alt
			}
		}
	}
	sortTeams(teams)
	return teams
}

// resplit pega cada par de times e refaz a divisão dos dois do melhor jeito
// (no 4x5, 126 jeitos por par), até nenhum par melhorar a diferença geral.
func resplit(teams []Team) []Team {
	key := func() (float64, float64) { return spread(teams), deviation(teams) }
	for range 50 {
		improved := false
		for a := range teams {
			for b := a + 1; b < len(teams); b++ {
				pool := append(slices.Clone(teams[a].Players), teams[b].Players...)
				per := len(teams[a].Players)
				bestS, bestD := key()
				bestA, bestB := teams[a].Players, teams[b].Players
				for mask := 1; mask < 1<<len(pool); mask += 2 {
					if bits.OnesCount(uint(mask)) != per {
						continue
					}
					var pa, pb []Player
					for i, p := range pool {
						if mask&(1<<i) != 0 {
							pa = append(pa, p)
						} else {
							pb = append(pb, p)
						}
					}
					teams[a].Players, teams[b].Players = pa, pb
					if s, d := key(); s < bestS-eps || (s < bestS+eps && d < bestD-eps) {
						bestS, bestD, bestA, bestB, improved = s, d, pa, pb, true
					}
				}
				teams[a].Players, teams[b].Players = bestA, bestB
			}
		}
		if !improved {
			break
		}
	}
	return teams
}

// eps é a folga para comparar somas de nota com casas decimais.
const eps = 1e-6

// Exact diz se o Equilibrar acha com certeza a melhor divisão para n pessoas em k times.
func Exact(n, k int) bool { return partitions(n, k) <= exhaustiveMax }

// partitions conta as divisões de n pessoas em k times do mesmo tamanho, sem contar a ordem dos times.
func partitions(n, k int) float64 {
	if k < 1 || n%k != 0 {
		return math.Inf(1)
	}
	per := n / k
	lf := func(x int) float64 { v, _ := math.Lgamma(float64(x + 1)); return v }
	return math.Round(math.Exp(lf(n) - float64(k)*lf(per) - lf(k)))
}

// exhaustive testa toda divisão. Cada time novo começa com o primeiro da lista
// que ainda não tem time, então nenhuma divisão aparece duas vezes. Ganha a menor
// diferença de soma; no empate, a menor diferença entre o melhor de cada time;
// no empate de novo, a primeira que apareceu.
func exhaustive(ps []Player, k int) []Team {
	n := len(ps)
	per := n / k
	side := make([]int, n)
	best := make([]int, n)
	sums := make([]float64, k)
	cnt := make([]int, k)
	bestS, bestT := math.Inf(1), math.Inf(1)
	top := func() float64 {
		tops := make([]float64, k)
		for t := range tops {
			tops[t] = math.Inf(-1)
		}
		for i, t := range side {
			tops[t] = max(tops[t], ps[i].Rating)
		}
		return slices.Max(tops) - slices.Min(tops)
	}
	var walk func(i, opened int)
	walk = func(i, opened int) {
		if i == n {
			s := slices.Max(sums) - slices.Min(sums)
			if s > bestS+eps {
				return
			}
			if t := top(); s < bestS-eps || t < bestT-eps {
				bestS, bestT = s, t
				copy(best, side)
			}
			return
		}
		for t := 0; t <= opened && t < k; t++ {
			if cnt[t] == per {
				continue
			}
			side[i], cnt[t], sums[t] = t, cnt[t]+1, sums[t]+ps[i].Rating
			// Time fechado não muda mais: se os fechados já passam da melhor diferença, corta.
			if cnt[t] < per || fullSpread(sums, cnt, per) <= bestS+eps {
				walk(i+1, max(opened, t+1))
			}
			cnt[t], sums[t] = cnt[t]-1, sums[t]-ps[i].Rating
		}
	}
	walk(0, 0)
	teams := make([]Team, k)
	for t := range teams {
		teams[t].Name = TeamNames[t]
	}
	for i, t := range best {
		teams[t].Players = append(teams[t].Players, ps[i])
	}
	return teams
}

// fullSpread é a diferença de soma entre os times que já estão completos.
func fullSpread(sums []float64, cnt []int, per int) float64 {
	lo, hi := math.Inf(1), math.Inf(-1)
	for t, s := range sums {
		if cnt[t] == per {
			lo, hi = min(lo, s), max(hi, s)
		}
	}
	return max(0, hi-lo)
}

// greedy põe cada um, do maior para o menor, no time de menor soma que ainda tem vaga.
func greedy(ps []Player, k int) []Team {
	per := len(ps) / k
	sorted := slices.Clone(ps)
	slices.SortStableFunc(sorted, func(a, b Player) int { return cmp.Compare(b.Rating, a.Rating) })
	teams := make([]Team, k)
	sums := make([]float64, k)
	for i := range teams {
		teams[i].Name = TeamNames[i]
	}
	for _, p := range sorted {
		pick := -1
		for i := range teams {
			if len(teams[i].Players) < per && (pick < 0 || sums[i] < sums[pick]) {
				pick = i
			}
		}
		teams[pick].Players = append(teams[pick].Players, p)
		sums[pick] += p.Rating
	}
	swaps(teams)
	return teams
}

// better diz se a divisão a ganha da b: menor diferença de soma e, no empate,
// menor diferença entre o melhor jogador de cada time.
func better(a, b []Team) bool {
	sa, sb := spread(a), spread(b)
	if math.Abs(sa-sb) > eps {
		return sa < sb
	}
	return topSpread(a) < topSpread(b)-eps
}

// topSpread é a diferença entre o melhor jogador do time mais forte nisso e o do mais fraco.
func topSpread(teams []Team) float64 {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, t := range teams {
		top := math.Inf(-1)
		for _, p := range t.Players {
			top = max(top, p.Rating)
		}
		lo, hi = min(lo, top), max(hi, top)
	}
	return hi - lo
}
