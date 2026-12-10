package mix

import (
	"errors"
	"math"
	mrand "math/rand/v2"
	"slices"
	"testing"
	"time"
)

// rated monta um mix com as notas dadas, na ordem de chegada.
func rated(size int, notes ...float64) Mix {
	m := withPlayers(len(notes), size)
	for i, r := range notes {
		m.Players[i].Rating = r
	}
	return m
}

// bestSplit acha por força bruta a menor diferença de média entre dois times.
func bestSplit(notes []float64) float64 {
	n, per := len(notes), len(notes)/2
	best := math.Inf(1)
	var walk func(i, taken int, a, b float64)
	walk = func(i, taken int, a, b float64) {
		if i == n {
			if taken == per {
				best = min(best, math.Abs(a-b)/float64(per))
			}
			return
		}
		walk(i+1, taken+1, a+notes[i], b)
		walk(i+1, taken, a, b+notes[i])
	}
	walk(0, 0, 0, 0)
	return best
}

func TestEqualizeTwoTeamsFindsTheBestSplit(t *testing.T) {
	notes := []float64{91, 88, 74, 70, 66, 63, 58, 52, 47, 31}
	m := rated(5, notes...)
	if err := m.Equalize(t0); err != nil {
		t.Fatal(err)
	}
	if want := bestSplit(notes); math.Abs(m.Spread()-want) > 1e-9 {
		t.Fatalf("diferença %.3f, a melhor possível é %.3f", m.Spread(), want)
	}
	if m.How != HowEven || len(m.Teams) != 2 || len(m.Teams[0].Players) != 5 || len(m.Teams[1].Players) != 5 {
		t.Fatalf("times errados: %+v", m)
	}
}

func TestEqualizeIsDeterministic(t *testing.T) {
	a, b := withPlayers(10, 5), withPlayers(10, 5)
	a.Equalize(t0)
	b.Equalize(t0)
	for i := range a.Teams {
		if !slices.Equal(a.Teams[i].Players, b.Teams[i].Players) {
			t.Fatalf("a mesma lista deu times diferentes: %v x %v", a.Teams, b.Teams)
		}
	}
}

func TestEqualizeTieGoesToCloserStars(t *testing.T) {
	// As duas divisões têm a mesma soma; ganha a que separa os dois melhores.
	p := func(r float64) Player { return Player{Rating: r} }
	together := []Team{{Players: []Player{p(90), p(80), p(10)}}, {Players: []Player{p(60), p(60), p(60)}}}
	apart := []Team{{Players: []Player{p(90), p(60), p(30)}}, {Players: []Player{p(80), p(60), p(40)}}}
	if !better(apart, together) || better(together, apart) {
		t.Fatal("no empate de soma, os dois melhores tinham que ficar separados")
	}
}

func TestEqualizeMoreTeams(t *testing.T) {
	m := withPlayers(20, 5)
	d := withPlayers(20, 5)
	if err := m.Equalize(t0); err != nil {
		t.Fatal(err)
	}
	d.Draw(nil, t0)
	if len(m.Teams) != 4 || m.Spread() > d.Spread()+1e-9 {
		t.Fatalf("4 times com diferença %.2f, o sorteio sem ruído dá %.2f", m.Spread(), d.Spread())
	}
	seen := map[string]bool{}
	for _, team := range m.Teams {
		if len(team.Players) != 5 {
			t.Fatalf("time com %d", len(team.Players))
		}
		for _, p := range team.Players {
			if seen[p.Name] {
				t.Fatalf("%s em dois times", p.Name)
			}
			seen[p.Name] = true
		}
	}
}

func TestEqualizeRedoesTeamsAndVeto(t *testing.T) {
	m := vetoMix(t)
	if m.How != HowDraw {
		t.Fatalf("sorteio tinha que marcar %q, marcou %q", HowDraw, m.How)
	}
	if err := m.BanMap(capOf(m, m.Veto.Turn()), "", m.Veto.Pool[0], false); err != nil {
		t.Fatal(err)
	}
	// A nota de um mudou: a divisão equilibrada agora é outra.
	m.Players[0].Rating = 0
	if err := m.Equalize(t0); err != nil {
		t.Fatal(err)
	}
	if m.How != HowEven || m.Veto == nil || len(m.Veto.Bans) != 0 {
		t.Fatalf("equilibrar depois do sorteio tinha que refazer o veto: %+v", m.Veto)
	}
	m.Reopen()
	if m.How != "" {
		t.Fatal("voltar pra lista tinha que apagar como os times saíram")
	}
	m.StartDraft(t0)
	if m.How != HowDraft {
		t.Fatalf("capitães tinha que marcar %q", HowDraft)
	}
}

// bestSpread acha por força bruta a menor diferença de soma entre k times do mesmo tamanho,
// pondo cada um em qualquer time (com ordem), sem a quebra de simetria do Equalize.
func bestSpread(notes []float64, k int) float64 {
	per := len(notes) / k
	sums, cnt := make([]float64, k), make([]int, k)
	best := math.Inf(1)
	var walk func(i int)
	walk = func(i int) {
		if i == len(notes) {
			best = min(best, slices.Max(sums)-slices.Min(sums))
			return
		}
		for t := range k {
			if cnt[t] < per {
				cnt[t]++
				sums[t] += notes[i]
				walk(i + 1)
				cnt[t]--
				sums[t] -= notes[i]
			}
		}
	}
	walk(0)
	return best
}

func randomNotes(rng *mrand.Rand, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = math.Round(30+rng.Float64()*60) + float64(rng.IntN(10))/10
	}
	return out
}

func TestEqualizeThreeTeamsIsExact(t *testing.T) {
	rng := mrand.New(mrand.NewPCG(7, 7))
	for range 3 {
		notes := randomNotes(rng, 15)
		m := rated(5, notes...)
		start := time.Now()
		if err := m.Equalize(t0); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); !testing.Short() && d > slow*200*time.Millisecond {
			t.Errorf("3x5 levou %v", d)
		}
		if want := bestSpread(notes, 3); spread(m.Teams) > want+1e-6 {
			t.Fatalf("3x5: diferença de soma %.3f, a melhor é %.3f", spread(m.Teams), want)
		}
	}
}

// Com 4 times o Equilibrar nunca perde para um monte de sorteios.
func TestEqualizeFourTeamsBeatsDraws(t *testing.T) {
	rng := mrand.New(mrand.NewPCG(1, 2))
	for _, size := range []int{4, 5} {
		for c := range 30 {
			notes := randomNotes(rng, 4*size)
			m := rated(size, notes...)
			start := time.Now()
			m.Equalize(t0)
			if d := time.Since(start); !testing.Short() && d > slow*3*time.Second { // folga para a suíte rodando em paralelo
				t.Errorf("4x%d levou %v", size, d)
			}
			for s := range 30 {
				d := rated(size, notes...)
				d.Draw(mrand.New(mrand.NewPCG(uint64(c), uint64(s))), t0)
				if spread(m.Teams) > spread(d.Teams)+1e-6 {
					t.Fatalf("4x%d caso %d: equilibrar %.2f, sorteio %.2f", size, c, spread(m.Teams), spread(d.Teams))
				}
			}
		}
	}
	if !Exact(16, 4) || Exact(20, 4) || !Exact(15, 3) {
		t.Fatal("o 4x4 e o 3x5 são exatos; o 4x5 não")
	}
}

func TestEqualizeAgainKeepsVeto(t *testing.T) {
	m := withPlayers(10, 5)
	if err := m.Equalize(t0); err != nil {
		t.Fatal(err)
	}
	if err := m.BanMap(capOf(m, m.Veto.Turn()), "", m.Veto.Pool[0], false); err != nil {
		t.Fatal(err)
	}
	teams := slices.Clone(m.Teams)
	if err := m.Equalize(t0); !errors.Is(err, ErrEven) {
		t.Fatalf("equilibrar de novo devia avisar que já está: %v", err)
	}
	if len(m.Veto.Bans) != 1 || !samePartition(teams, m.Teams) {
		t.Fatal("equilibrar de novo mexeu nos times ou no veto")
	}
}
