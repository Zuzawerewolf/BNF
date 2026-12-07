package stats_test

import (
	"math"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func view(t *testing.T) (*stats.View, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	return stats.Build(fake.New(now).Snapshot(now), now), now
}

func TestBuildPositionsAndOrder(t *testing.T) {
	v, _ := view(t)
	if n := len(v.Available()); n != 5 {
		t.Fatalf("%d jogadores com dados, queria 5", n)
	}
	for i, p := range v.Players[:5] {
		if p.Position != i+1 {
			t.Errorf("%s na posição %d, queria %d", p.Name, p.Position, i+1)
		}
	}
	for _, p := range v.Players[5:] {
		if p.Available() || p.Position != 0 {
			t.Errorf("%s sem dados não pode ter posição", p.Name)
		}
	}
	if v.Players[0].ID != fake.ID(1) {
		t.Errorf("Alfa tem os melhores números e devia liderar a nota; líder é %s", v.Players[0].Name)
	}
	if v.Players[0].Persona == "" || v.Players[0].Avatar == "" {
		t.Error("nome e avatar da Steam não chegaram no jogador")
	}
}

func TestScoreRange(t *testing.T) {
	v, _ := view(t)
	for _, p := range v.Available() {
		s := p.ScoreValue()
		if s == nil || *s < 0 || *s > 100 || math.IsNaN(*s) {
			t.Errorf("%s: nota fora de 0–100: %v", p.Name, s)
		}
	}
}

func TestScoreEqualWeightTies(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	a := &leetify.Profile{TotalMatches: 20, Ranks: leetify.Ranks{Leetify: f(2), Premier: f(1000)}}
	b := &leetify.Profile{TotalMatches: 20, Ranks: leetify.Ranks{Leetify: f(0), Premier: f(20000)}}
	s := stats.ComputeScores(map[string]*leetify.Profile{"a": a, "b": b})
	if *s["a"].Value != 50 || *s["b"].Value != 50 {
		t.Fatalf("peso 3 e 3: quem lidera um e fica por último no outro empata em 50; veio %v e %v", *s["a"].Value, *s["b"].Value)
	}
}

func TestScoreRedistributesMissingWeight(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	a := &leetify.Profile{TotalMatches: 50, Ranks: leetify.Ranks{Leetify: f(2)}, Rating: leetify.Rating{Aim: f(90)}}
	b := &leetify.Profile{TotalMatches: 5, Ranks: leetify.Ranks{Leetify: f(-1)}, Rating: leetify.Rating{Aim: f(40)}}
	s := stats.ComputeScores(map[string]*leetify.Profile{"a": a, "b": b})
	if *s["a"].Value != 100 || *s["b"].Value != 0 {
		t.Fatalf("com só dois componentes o melhor fica com 100 e o pior com 0; veio %v e %v", *s["a"].Value, *s["b"].Value)
	}
	if s["a"].LowData || !s["b"].LowData {
		t.Error("LowData deveria marcar só quem tem menos de 10 partidas")
	}
}

func TestStreakFormAces(t *testing.T) {
	v, _ := view(t)
	alfa, charlie := v.ByID[fake.ID(1)], v.ByID[fake.ID(3)]
	if alfa.Streak != 5 {
		t.Errorf("Alfa: sequência %d, queria 5 vitórias", alfa.Streak)
	}
	if charlie.Streak != -10 && charlie.Streak != -12 {
		t.Errorf("Charlie: sequência %d, queria derrotas", charlie.Streak)
	}
	if len(alfa.Form) != 6 || alfa.Form[len(alfa.Form)-1] != "win" || alfa.Form[0] != "loss" {
		t.Errorf("forma do Alfa errada (da mais antiga para a mais nova): %v", alfa.Form)
	}
	if alfa.Aces != 1 {
		t.Errorf("Alfa: %d aces, queria 1", alfa.Aces)
	}
	if alfa.KD == nil || *alfa.KD <= 1 {
		t.Errorf("Alfa: K/D %v, queria > 1", alfa.KD)
	}
}

func TestFeedSplitsSidesAndMergesParty(t *testing.T) {
	v, _ := view(t)
	if n := len(v.Feed); n != 23 {
		t.Fatalf("feed com %d itens, queria 23 (a partida com amigo do outro lado vira dois itens)", n)
	}
	for i := 1; i < len(v.Feed); i++ {
		if v.Feed[i].At.After(v.Feed[i-1].At) {
			t.Fatal("feed fora de ordem")
		}
	}
	var party, rival int
	for _, it := range v.Feed {
		if it.MatchID == "duo-0" {
			if len(it.Players) == 2 {
				party++
			} else if len(it.Players) == 1 && it.Players[0].ID == fake.ID(4) {
				rival++
			}
		}
	}
	if party != 1 || rival != 1 {
		t.Errorf("duo-0: party=%d rival=%d, queria 1 e 1", party, rival)
	}
}

func TestDuosAndMates(t *testing.T) {
	v, _ := view(t)
	if len(v.Duos) != 1 {
		t.Fatalf("queria só a dupla Alfa+Bravo (rival não é dupla), veio %+v", v.Duos)
	}
	d := v.BestDuo(5)
	if d == nil || d.Matches != 6 || d.Wins != 5 {
		t.Fatalf("melhor dupla errada: %+v", d)
	}
	if v.BestDuo(7) != nil {
		t.Error("com mínimo de 7 partidas não há dupla")
	}
	m := v.ByID[fake.ID(1)].Mates
	if len(m) != 1 || m[0].ID != fake.ID(2) || m[0].Matches != 6 {
		t.Errorf("parceiros do Alfa: %+v", m)
	}
}

func TestRankings(t *testing.T) {
	v, _ := view(t)
	if r := v.Ranking("reaction"); r == nil || r.Entries[0].ID != fake.ID(5) {
		t.Error("Reaction Time: menor é melhor, Eco (550 ms) deveria liderar")
	}
	if r := v.Ranking("premier"); r == nil || len(r.Entries) != 4 {
		t.Error("Premier: quem não tem Premier fica fora do rank")
	}
	if r := v.Ranking("premier"); r.Entries[0].Value != 21500 {
		t.Errorf("Premier não pode ser recalculado; veio %v", r.Entries[0].Value)
	}
	for _, def := range stats.Rankings {
		if v.Ranking(def.ID) == nil {
			t.Errorf("rank %q sumiu da view", def.ID)
		}
	}
}

func TestGroupMaps(t *testing.T) {
	v, _ := view(t)
	got := map[string]stats.GroupMap{}
	for _, g := range v.Maps {
		got[g.Map] = g
	}
	if g := got["de_mirage"]; g.Matches != 7 || g.Best != fake.ID(1) {
		t.Errorf("Mirage: %+v", g)
	}
	if g := got["de_nuke"]; g.Best != "" {
		t.Errorf("Nuke tem só 3 partidas de um jogador; ninguém manda: %+v", g)
	}
}

func TestFindPlayer(t *testing.T) {
	v, _ := view(t)
	for q, want := range map[string]string{"alfa": fake.ID(1), "BRA": fake.ID(2), fake.ID(3): fake.ID(3)} {
		if p := v.FindPlayer(q); p == nil || p.ID != want {
			t.Errorf("FindPlayer(%q) = %v", q, p)
		}
	}
	if v.FindPlayer("zzz") != nil {
		t.Error("busca sem resultado deveria devolver nil")
	}
}

func TestEmptySnapshot(t *testing.T) {
	now := time.Now()
	w := fake.New(now)
	s := w.Snapshot(now)
	for id := range s.Entries {
		s.Entries[id] = nil
	}
	v := stats.Build(s, now)
	if len(v.Available()) != 0 || len(v.Feed) != 0 {
		t.Error("sem dados, a view tem que ficar vazia sem quebrar")
	}
}
