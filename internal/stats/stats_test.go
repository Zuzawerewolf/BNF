package stats_test

import (
	"math"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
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
		if s == nil || *s < stats.MinScore || *s > 100 || math.IsNaN(*s) {
			t.Errorf("%s: nota fora de 10–100: %v", p.Name, s)
		}
	}
}

func ptr(v float64) *float64 { return &v }

// player monta um jogador com todos os componentes do perfil no meio das escalas (50) e sequência 0.
// Sem partidas do /matches, então sem HLTV: cada teste põe as suas.
func player(id string, matches float64) *stats.Player {
	return &stats.Player{ID: id, Name: id, Streak: 0, Form: []string{"tie"},
		Profile: &leetify.Profile{TotalMatches: matches, Winrate: ptr(0.5),
			Ranks:  leetify.Ranks{Leetify: ptr(0), Premier: ptr(15000)},
			Rating: leetify.Rating{Aim: ptr(50), Positioning: ptr(50), Utility: ptr(50)},
			Stats: leetify.Stats{AccuracyHead: ptr(17.5), ReactionTimeMs: ptr(600), Preaim: ptr(11), SprayAccuracy: ptr(37.5),
				CounterStrafingGoodShotsRatio: ptr(75), TradeKillsSuccessPercentage: ptr(45), FlashbangHitFriendPerFlashbang: ptr(0.4),
				FlashbangLeadingToKill: ptr(6)}}}
}

func scores(ps ...*stats.Player) map[string]*stats.Score { return stats.ComputeScores(ps) }

func TestScoreMinimumIsTen(t *testing.T) {
	p := &stats.Player{ID: "ruim", Profile: &leetify.Profile{TotalMatches: 3,
		Ranks: leetify.Ranks{Leetify: ptr(-9)}, Rating: leetify.Rating{Aim: ptr(0)}}}
	s := scores(p)["ruim"]
	if s.Value == nil || *s.Value != stats.MinScore {
		t.Fatalf("o pior caso (tudo no fundo e sem Premier) fica no mínimo %v; veio %v", stats.MinScore, s.Value)
	}
	if !s.LowData {
		t.Error("com 3 partidas a nota é instável")
	}
	// Com Premier, mas tudo no fundo da régua: o mínimo vale do mesmo jeito.
	p.Profile.Ranks.Premier = ptr(500)
	if s := scores(p)["ruim"]; s.Penalty != 0 || *s.Value != stats.MinScore {
		t.Errorf("com Premier e base quase 0, queria %v sem punição; veio %v (punição %v)", stats.MinScore, *s.Value, s.Penalty)
	}
}

func TestScoreNoPremierPenalty(t *testing.T) {
	a, b := player("a", 500), player("b", 500)
	b.Profile.Ranks.Premier = nil
	s := scores(a, b)
	if s["a"].Penalty != 0 || s["b"].Penalty != stats.NoPremierPenalty {
		t.Fatalf("punição: a=%v b=%v", s["a"].Penalty, s["b"].Penalty)
	}
	// Tudo está no meio da escala (50), então sem Premier a base continua a mesma:
	// a diferença na nota é só a punição, sem cobrar duas vezes.
	if d := *s["a"].Value - *s["b"].Value; math.Abs(d-stats.NoPremierPenalty) > 1e-6 {
		t.Errorf("sem Premier devia custar %v pontos; custou %.1f (a=%v b=%v)", stats.NoPremierPenalty, d, *s["a"].Value, *s["b"].Value)
	}
}

func TestScoreMoreMatchesRanksHigher(t *testing.T) {
	few, mid, lots := player("few", 40), player("mid", 400), player("lots", 4000)
	s := scores(few, mid, lots)
	f, m, l := *s["few"].Value, *s["mid"].Value, *s["lots"].Value
	if !(f < m && m < l) {
		t.Fatalf("com o resto igual, mais partidas fica na frente: 40=%v 400=%v 4000=%v", f, m, l)
	}
	if l-f > stats.VolumeBonus {
		t.Errorf("volume não pode abrir mais de %v pontos; abriu %.1f", stats.VolumeBonus, l-f)
	}
}

func TestScoreWeightsOrder(t *testing.T) {
	want := []string{"premier_peak", "premier", "hltv", "leetify", "multikills", "flash_kill", "aim"}
	for i, id := range want {
		if stats.ScoreComponents[i].ID != id {
			t.Fatalf("componente %d é %q, queria %q", i, stats.ScoreComponents[i].ID, id)
		}
	}
	w := map[string]float64{}
	for i, c := range stats.ScoreComponents {
		w[c.ID] = c.Weight
		if i > 0 && c.Weight > stats.ScoreComponents[i-1].Weight {
			t.Errorf("%s pesa mais que o anterior", c.ID)
		}
		if c.Weight < 1 {
			t.Errorf("%s pesa menos que 1", c.ID)
		}
	}
	for id, x := range map[string]float64{"premier_peak": 1.5, "premier": 1.4, "hltv": 1.35, "leetify": 1.3, "multikills": 1.25, "flash_kill": 1.2,
		"aim": 1.15, "utility": 1.1, "positioning": 1.1, "streak": 1.05, "hs": 1, "reaction": 1} {
		if w[id] != x {
			t.Errorf("%s pesa %v, queria %v", id, w[id], x)
		}
	}
	// O mesmo ganho num componente pesado sobe mais a nota que num leve.
	a, b := player("a", 500), player("b", 500)
	a.Profile.Ranks.Leetify = ptr(2)         // +20 na escala do Leetify Rating (peso 1,3)
	b.Profile.Stats.AccuracyHead = ptr(22.5) // +20 na escala do Head Accuracy (peso 1)
	s := scores(a, b)
	if *s["a"].Value <= *s["b"].Value {
		t.Errorf("Leetify Rating pesa mais que Head Accuracy: %v vs %v", *s["a"].Value, *s["b"].Value)
	}
}

func TestScoreMissingComponentIsNotZero(t *testing.T) {
	a, b := player("a", 500), player("b", 500)
	b.Profile.Rating.Aim = nil
	b.Profile.Stats.FlashbangLeadingToKill = nil
	s := scores(a, b)
	if *s["a"].Value != *s["b"].Value {
		t.Errorf("componente ausente sai da conta, não vira 0: %v vs %v", *s["a"].Value, *s["b"].Value)
	}
	for _, c := range s["b"].Components {
		if (c.ID == "aim" || c.ID == "flash_kill") && (c.Normalized != nil || c.Weight != 0) {
			t.Errorf("%s ausente ficou com valor %v e peso %v", c.ID, c.Normalized, c.Weight)
		}
	}
	sum := 0.0
	for _, c := range s["b"].Components {
		sum += c.Weight
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Errorf("os pesos do jogador somam %v, queria 1", sum)
	}
}

func TestScoreScaleIsFixed(t *testing.T) {
	// A nota de um não muda porque outro entrou na matilha.
	a := player("a", 500)
	alone := *scores(a)["a"].Value
	b := player("b", 5000)
	b.Profile.Ranks.Premier, b.Profile.Ranks.Leetify = ptr(30000), ptr(5)
	if got := *scores(a, b)["a"].Value; got != alone {
		t.Errorf("nota mudou de %v para %v com outro jogador", alone, got)
	}
}

func TestPremierPeakAndHLTV(t *testing.T) {
	rt := 11
	p := player("a", 500)
	p.Matches = []store.PlayerMatch{{ID: "m", Rounds: 24, Kills: 18, Deaths: 16, Multi1k: 8, Multi2k: 5}}
	p.Profile.RecentMatches = []leetify.RecentMatch{
		{ID: "1", DataSource: "matchmaking", Rank: ptr(16000), RankType: &rt},
		{ID: "2", DataSource: "matchmaking_competitive", Rank: ptr(17)},
		{ID: "3", DataSource: "matchmaking", Rank: ptr(99999), RankType: ptr2(7)},
	}
	raw := map[string]float64{}
	for _, c := range scores(p)["a"].Components {
		if c.Raw != nil {
			raw[c.ID] = *c.Raw
		}
	}
	if raw["premier_peak"] != 16000 || raw["premier"] != 15000 {
		t.Errorf("Premier Peak %v (queria 16000), atual %v", raw["premier_peak"], raw["premier"])
	}
	// 24 rounds, 18 kills, 16 mortes, 8 rounds de 1 kill e 5 de 2 kills, pela fórmula do HLTV 1.0.
	want := (18.0/24/0.679 + 0.7*8.0/24/0.317 + 28.0/24/1.277) / 2.7
	if math.Abs(raw["hltv"]-want) > 1e-9 {
		t.Errorf("HLTV %v, queria %v", raw["hltv"], want)
	}
	if stats.HLTV(nil) != nil || stats.HLTV([]store.PlayerMatch{{Rounds: 0, Kills: 3}}) != nil {
		t.Error("sem rounds não há HLTV")
	}
}

func ptr2(v int) *int { return &v }

func TestMultikills(t *testing.T) {
	var c stats.ScoreComponent
	for _, x := range stats.ScoreComponents {
		if x.ID == "multikills" {
			c = x
		}
	}
	if c.Weight != 1.25 || c.Lo != 0 || c.Hi != 8 || !c.Ours {
		t.Errorf("Multikills: peso %v, régua %v→%v, nossa=%v; queria 1.25, 0→8, nossa", c.Weight, c.Lo, c.Hi, c.Ours)
	}

	// 3 rounds com 3+ kills em 50 rounds = 6 a cada 100 rounds. Partida sem rounds não conta.
	ms := []store.PlayerMatch{{Rounds: 24, Multi3k: 1, Multi4k: 1}, {Rounds: 26, Multi5k: 1}, {Rounds: 0, Multi3k: 9}}
	if m := stats.Multikills(ms); m == nil || math.Abs(*m-6) > 1e-9 {
		t.Errorf("Multikills = %v, queria 6", m)
	}
	if stats.Multikills(nil) != nil {
		t.Error("sem partidas não há Multikills")
	}
}

func TestScoreUsesFilteredMatches(t *testing.T) {
	// A Nota lê só o que chega no Player: tirar uma partida muda o HLTV.
	a, b := player("a", 500), player("b", 500)
	base := store.PlayerMatch{ID: "m", Rounds: 24, Kills: 18, Deaths: 16, Multi1k: 8, Multi2k: 5}
	a.Matches = []store.PlayerMatch{base}
	b.Matches = append([]store.PlayerMatch{base}, store.PlayerMatch{ID: "carregada", Rounds: 13, Kills: 30, Deaths: 0, Multi5k: 6})
	s := scores(a, b)
	if *s["b"].Value <= *s["a"].Value {
		t.Errorf("a partida a mais devia subir o HLTV de b: %v vs %v", *s["b"].Value, *s["a"].Value)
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
	if r := v.Ranking("clutch"); r == nil || r.Entries[0].ID != fake.ID(5) || r.Entries[0].Value != 0.5 {
		t.Errorf("Clutch devia vir de rating.clutch, maior primeiro: %+v", r)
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
