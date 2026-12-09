package stats_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/faceit"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/friends"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/steam"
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

// player monta um jogador com todos os componentes do perfil no meio das escalas (50) e sequência 0,
// FACEIT com 1.000,5 de Elo (50 na régua) e sem patente por mapa nem horas da Steam.
// Sem partidas do /matches, então sem HLTV: cada teste põe as suas.
func player(id string, matches float64) *stats.Player {
	return &stats.Player{ID: id, Name: id, Streak: 0, Form: []string{"tie"},
		Profile: &leetify.Profile{TotalMatches: matches, Winrate: ptr(0.45),
			Ranks:  leetify.Ranks{Leetify: ptr(-0.5), Premier: ptr(15000), Faceit: ptr(5), FaceitElo: ptr(1000.5)},
			Rating: leetify.Rating{Aim: ptr(50), Positioning: ptr(50), Utility: ptr(50)},
			Stats: leetify.Stats{AccuracyHead: ptr(15), ReactionTimeMs: ptr(600), Preaim: ptr(11.5), SprayAccuracy: ptr(32.5),
				CounterStrafingGoodShotsRatio: ptr(75), TradeKillsSuccessPercentage: ptr(40), FlashbangHitFriendPerFlashbang: ptr(0.475),
				FlashbangLeadingToKill: ptr(6)}}}
}

// comp acha o componente da conta pelo id.
func comp(t *testing.T, s *stats.Score, id string) stats.ComponentScore {
	t.Helper()
	for _, c := range s.Components {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("componente %q não está na conta", id)
	return stats.ComponentScore{}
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
	want := []string{"premier_peak", "premier", "hltv", "leetify", "faceit", "hours", "multikills", "map_rank", "flash_kill",
		"aim", "hs", "preaim", "utility", "positioning", "streak", "reaction", "spray", "strafe", "trades", "flash_friend", "winrate"}
	if len(stats.ScoreComponents) != len(want) {
		t.Fatalf("%d componentes, queria %d", len(stats.ScoreComponents), len(want))
	}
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
	for id, x := range map[string]float64{"premier_peak": 1.5, "premier": 1.4, "hltv": 1.35, "leetify": 1.3, "faceit": 1.3, "hours": 1.3,
		"multikills": 1.25, "map_rank": 1.25, "flash_kill": 1.2, "aim": 1.15, "hs": 1.15, "preaim": 1.15, "utility": 1.1, "positioning": 1.1,
		"streak": 1.05, "reaction": 1.05, "spray": 1, "strafe": 1, "trades": 1, "flash_friend": 1, "winrate": 1} {
		if w[id] != x {
			t.Errorf("%s pesa %v, queria %v", id, w[id], x)
		}
	}
	// O mesmo ganho num componente pesado sobe mais a nota que num leve. Cada um sozinho,
	// para o bônus de "melhor que a média" não entrar na comparação.
	a, b := player("a", 500), player("b", 500)
	a.Profile.Ranks.Leetify = ptr(1.3)                      // +20 na escala do Leetify Rating (peso 1,3)
	b.Profile.Stats.CounterStrafingGoodShotsRatio = ptr(85) // +20 na escala do Counter-Strafing (peso 1)
	s := map[string]*stats.Score{"a": scores(a)["a"], "b": scores(b)["b"]}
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
	// A régua não muda porque outro entrou na matilha. Aqui os números do perfil que entram
	// no "melhor que a média" são iguais, então o bônus também não muda.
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

func TestScoreNewScales(t *testing.T) {
	type rule struct{ w, lo, hi float64 }
	want := map[string]rule{
		"hltv":         {1.35, 0.6, 1.4},
		"leetify":      {1.3, -5, 4},
		"faceit":       {1.3, 0, 2001},
		"hours":        {1.3, 0, 4000},
		"map_rank":     {1.25, 0, 18},
		"hs":           {1.15, 5, 25},
		"preaim":       {1.15, 16, 7},
		"reaction":     {1.05, 750, 450},
		"spray":        {1, 20, 45},
		"trades":       {1, 20, 60},
		"winrate":      {1, 0.2, 0.7},
		"flash_friend": {1, 0.95, 0},
	}
	for _, c := range stats.ScoreComponents {
		r, ok := want[c.ID]
		if !ok {
			continue
		}
		delete(want, c.ID)
		if c.Weight != r.w || c.Lo != r.lo || c.Hi != r.hi {
			t.Errorf("%s: peso %v, régua %v→%v; queria %v, %v→%v", c.ID, c.Weight, c.Lo, c.Hi, r.w, r.lo, r.hi)
		}
	}
	for id := range want {
		t.Errorf("componente %q sumiu", id)
	}
	// Na ponta da régua nova vale 100: HLTV 1.4, Leetify +4, 25% de cabeça.
	p := player("a", 500)
	p.Profile.Ranks.Leetify, p.Profile.Stats.AccuracyHead = ptr(4), ptr(25)
	p.Matches = []store.PlayerMatch{{Rounds: 20, Kills: 40, Deaths: 0, Multi2k: 20}}
	s := scores(p)["a"]
	for _, id := range []string{"leetify", "hs", "hltv"} {
		if c := comp(t, s, id); c.Normalized == nil || *c.Normalized != 100 {
			t.Errorf("%s no topo devia valer 100; veio %v", id, c.Normalized)
		}
	}
}

func TestMapRankUsesPeakAndSkipsUnranked(t *testing.T) {
	ct, wm, pr := 12, 7, 11
	p := player("a", 500)
	p.Profile.Ranks.Competitive = []leetify.MapRank{
		{MapName: "de_mirage", Rank: 10},
		{MapName: "de_anubis", Rank: 12},
		{MapName: "de_inferno", Rank: 0},  // sem patente agora
		{MapName: "de_ancient", Rank: 0},  // sem patente e sem partida: sai da média
		{MapName: "de_vertigo", Rank: 18}, // fora da lista de mapas
	}
	p.Profile.RecentMatches = []leetify.RecentMatch{
		{ID: "1", DataSource: "matchmaking_competitive", MapName: "de_mirage", Rank: ptr(15), RankType: &ct}, // pico no Mirage
		{ID: "2", DataSource: "matchmaking_competitive", MapName: "de_mirage", Rank: ptr(11)},
		{ID: "3", DataSource: "matchmaking_competitive", MapName: "de_inferno", Rank: ptr(8)},          // teve patente no Inferno
		{ID: "4", DataSource: "matchmaking_competitive", MapName: "de_anubis", Rank: ptr(30)},          // fora de 1–18
		{ID: "5", DataSource: "matchmaking", MapName: "de_dust2", Rank: ptr(20000)},                    // Premier
		{ID: "6", DataSource: "matchmaking_wingman", MapName: "de_nuke", Rank: ptr(18), RankType: &wm}, // Wingman
		{ID: "7", DataSource: "matchmaking_competitive", MapName: "de_nuke", Rank: ptr(17), RankType: &wm},
		{ID: "8", DataSource: "matchmaking", MapName: "de_anubis", Rank: ptr(14), RankType: &ct}, // Competitivo como chega da API
		{ID: "9", DataSource: "matchmaking", MapName: "de_cache", Rank: ptr(16), RankType: &pr},  // Premier com rank baixo
		{ID: "10", DataSource: "matchmaking", MapName: "de_ancient", Rank: ptr(9)},               // sem rank_type: não é Competitivo
	}
	peaks := stats.MapPeaks(p)
	got := map[string]float64{}
	for _, m := range peaks {
		got[m.Map] = m.Rank
	}
	want := map[string]float64{"de_anubis": 14, "de_inferno": 8, "de_mirage": 15}
	if len(got) != len(want) {
		t.Fatalf("mapas com patente: %+v, queria %v", peaks, want)
	}
	for m, r := range want {
		if got[m] != r {
			t.Errorf("%s: pico %v, queria %v", m, got[m], r)
		}
	}
	if peaks[0].Map != "de_anubis" || peaks[2].Map != "de_mirage" {
		t.Errorf("ordem errada: %+v", peaks)
	}
	c := comp(t, scores(p)["a"], "map_rank")
	if c.Raw == nil || math.Abs(*c.Raw-37.0/3) > 1e-9 {
		t.Fatalf("Patente por mapa = %v, queria a média dos picos (14+8+15)/3", c.Raw)
	}
	if math.Abs(*c.Normalized-37.0/3/18*100) > 1e-9 {
		t.Errorf("régua 0→18: %v", *c.Normalized)
	}

	// Um mapa só no Global Elite vale 100: os mapas sem patente não puxam para baixo.
	ge := player("ge", 500)
	ge.Profile.Ranks.Competitive = []leetify.MapRank{{MapName: "de_nuke", Rank: 18}, {MapName: "de_mirage", Rank: 0}}
	if c := comp(t, scores(ge)["ge"], "map_rank"); c.Normalized == nil || *c.Normalized != 100 {
		t.Errorf("Global Elite num mapa só devia valer 100; veio %v", c.Normalized)
	}
	// Sem patente em nenhum mapa, o componente sai da conta.
	if c := comp(t, scores(player("x", 500))["x"], "map_rank"); c.Raw != nil || c.Weight != 0 {
		t.Errorf("sem patente o componente sai da conta; veio %v com peso %v", c.Raw, c.Weight)
	}
}

func TestHoursComponent(t *testing.T) {
	for _, tc := range []struct {
		min  int
		has  bool
		want *float64
	}{
		{2000 * 60, true, ptr(50)},
		{4000 * 60, true, ptr(100)},
		{9000 * 60, true, ptr(100)}, // acima de 4000 h trava em 100
		{0, true, ptr(0)},
		{5000 * 60, false, nil}, // sem horas, sai da conta
	} {
		p := player("a", 500)
		p.SteamCS = &steam.CS2{Minutes: tc.min, HasTime: tc.has}
		c := comp(t, scores(p)["a"], "hours")
		switch {
		case tc.want == nil && (c.Normalized != nil || c.Weight != 0):
			t.Errorf("%d min sem HasTime: queria fora da conta, veio %v", tc.min, c.Normalized)
		case tc.want != nil && (c.Normalized == nil || math.Abs(*c.Normalized-*tc.want) > 1e-9):
			t.Errorf("%d min: queria %v, veio %v", tc.min, *tc.want, c.Normalized)
		}
	}
	if c := comp(t, scores(player("b", 500))["b"], "hours"); c.Raw != nil {
		t.Error("sem SteamCS não há horas")
	}
}

func TestFaceitElo(t *testing.T) {
	// Sem FACEIT nenhum: 700 de Elo, marcado como valor de quem não tem o dado.
	p := player("a", 500)
	p.Profile.Ranks.Faceit, p.Profile.Ranks.FaceitElo = nil, nil
	c := comp(t, scores(p)["a"], "faceit")
	want := 700.0 / 2001 * 100
	if c.Raw == nil || *c.Raw != stats.NoFaceitElo || math.Abs(*c.Normalized-want) > 1e-9 || !c.Fallback || c.Weight == 0 {
		t.Fatalf("sem FACEIT devia valer 700 de Elo (%.2f na régua) e contar peso; veio %+v", want, c)
	}
	// Elo 0 do Leetify é sem FACEIT também. O nível sozinho não entra: a régua é de Elo.
	p.Profile.Ranks.Faceit, p.Profile.Ranks.FaceitElo = ptr(10), ptr(0)
	if c := comp(t, scores(p)["a"], "faceit"); !c.Fallback || *c.Raw != 700 {
		t.Errorf("Elo 0 é sem FACEIT; veio %+v", c)
	}
	// Leetify sozinho: 0 vale 0 e 2001 vale 100.
	p.Profile.Ranks.FaceitElo = ptr(1000.5)
	if c := comp(t, scores(p)["a"], "faceit"); c.Fallback || *c.Raw != 1000.5 || math.Abs(*c.Normalized-50) > 1e-9 {
		t.Errorf("ranks.faceit_elo 1000,5 devia dar 50; veio %+v", c)
	}
	// Acima de 2001 trava em 100.
	p.Profile.Ranks.FaceitElo = ptr(3500)
	if c := comp(t, scores(p)["a"], "faceit"); *c.Raw != 3500 || *c.Normalized != 100 {
		t.Errorf("Elo 3500 devia travar em 100; veio %+v", c)
	}
	// A FACEIT Data API vem antes do Leetify.
	p.Faceit = &faceit.Player{ID: "x", Level: 9, Elo: 1800}
	if c := comp(t, scores(p)["a"], "faceit"); *c.Raw != 1800 {
		t.Errorf("com a FACEIT Data API, vale o Elo dela; veio %v", *c.Raw)
	}
	if e := p.FaceitElo(); e == nil || *e != 1800 {
		t.Errorf("FaceitElo do card do perfil tem que ser o mesmo da nota; veio %v", e)
	}
	// API sem Elo (0) cai no Leetify.
	p.Faceit.Elo = 0
	if c := comp(t, scores(p)["a"], "faceit"); *c.Raw != 3500 {
		t.Errorf("API sem Elo devia cair no ranks.faceit_elo; veio %v", *c.Raw)
	}
	// Fora da Nota do Grupo (partida de pro), sem dado o componente sai da conta.
	m := &leetify.Match{Stats: []leetify.MatchPlayerStats{{Steam64ID: "1", Name: "pro", RoundsCount: 24, TotalKills: 20, TotalDeaths: 15, LeetifyRating: ptr(0.05)}}}
	notes := stats.ScoreMatch(m)
	if c := comp(t, notes[0].Score, "faceit"); c.Raw != nil {
		t.Errorf("na conta de uma partida o FACEIT ausente não vira 700 de Elo; veio %v", *c.Raw)
	}
	// Só os 700 de Elo não bastam para ter nota.
	empty := &stats.Player{ID: "vazio", Profile: &leetify.Profile{TotalMatches: 50}}
	if s := scores(empty)["vazio"]; s.Value != nil {
		t.Errorf("perfil sem nenhum número não tem nota; veio %v", *s.Value)
	}
}

func TestBetterBonus(t *testing.T) {
	// Os números do bônus que não estão na régua (Flashbangs Thrown e HE Damage) mudam só o
	// bônus: a base fica igual e a diferença na nota é 0,5 por linha.
	a, b, c := player("a", 500), player("b", 500), player("c", 500)
	for _, p := range []*stats.Player{a, b, c} {
		p.Profile.Stats.FlashbangThrown, p.Profile.Stats.HEFoesDamageAvg = ptr(5), ptr(7)
	}
	a.Profile.Stats.FlashbangThrown, a.Profile.Stats.HEFoesDamageAvg = ptr(8), ptr(10)
	pack := []*stats.Player{a, b, c}
	if len(stats.CompareLines) != 13 {
		t.Errorf("%d linhas comparadas; a página /nota fala em 13 (até 6,5 pontos)", len(stats.CompareLines))
	}
	s := scores(a, b, c)
	if s["a"].Better != 2 || s["a"].Bonus != 2*stats.BetterBonus {
		t.Fatalf("a: %d linhas melhores, bônus %v; queria 2 e %v", s["a"].Better, s["a"].Bonus, 2*stats.BetterBonus)
	}
	if s["b"].Better != 0 || s["b"].Bonus != 0 {
		t.Errorf("b está abaixo da média: %d linhas, bônus %v", s["b"].Better, s["b"].Bonus)
	}
	if s["a"].Base != s["b"].Base {
		t.Errorf("a base não depende do bônus: %v vs %v", s["a"].Base, s["b"].Base)
	}
	if d := *s["a"].Value - *s["b"].Value; math.Abs(d-1) > 1e-6 {
		t.Errorf("duas linhas melhores valem 1 ponto; diferença %v", d)
	}
	// A contagem do bônus é a mesma da tela.
	for _, p := range pack {
		if n := stats.CountBetter(stats.CompareToPack(p, pack)); n != s[p.ID].Better {
			t.Errorf("%s: tela conta %d, nota conta %d", p.ID, n, s[p.ID].Better)
		}
	}
	// K/D (Nas partidas recentes) também conta.
	a.KD, b.KD, c.KD = ptr(1.5), ptr(1), ptr(1)
	if got := scores(a, b, c)["a"].Better; got != 3 {
		t.Errorf("com K/D acima da média, queria 3 linhas; veio %d", got)
	}
	// A média não depende da ordem da matilha.
	get := func(p *stats.Player) *float64 { return p.KD }
	x, y := stats.Average([]*stats.Player{a, b, c}, get), stats.Average([]*stats.Player{c, a, b}, get)
	if x == nil || *x != *y {
		t.Errorf("média depende da ordem: %v vs %v", x, y)
	}
	if stats.Average(nil, get) != nil || stats.Compare(ptr(1), ptr(0), true) != "" || stats.Compare(nil, ptr(1), true) != "" ||
		stats.Compare(ptr(math.NaN()), ptr(1), true) != "" || stats.Compare(ptr(1.04), ptr(1), true) != "" {
		t.Error("sem média, média zero, NaN ou diferença abaixo de 5% não marcam a linha")
	}
	if stats.Compare(ptr(1.06), ptr(1), true) != "up" || stats.Compare(ptr(1.06), ptr(1), false) != "down" {
		t.Error("6% acima é melhor quando maior é melhor e pior quando menor é melhor")
	}
}

func TestBonusRespectsLimits(t *testing.T) {
	// Tudo no topo, com bônus: a nota não passa de 100.
	pack := []*stats.Player{}
	for _, id := range []string{"top", "m1", "m2"} {
		p := player(id, 5000)
		p.Profile.Stats.FlashbangThrown, p.Profile.Stats.HEFoesDamageAvg = ptr(5), ptr(7)
		pack = append(pack, p)
	}
	top := pack[0]
	top.Profile.Ranks.Premier, top.Profile.Ranks.Leetify, top.Profile.Ranks.FaceitElo = ptr(30000), ptr(4), ptr(2001)
	top.Profile.Rating = leetify.Rating{Aim: ptr(100), Positioning: ptr(100), Utility: ptr(100)}
	top.Profile.Stats.FlashbangThrown, top.Profile.Stats.HEFoesDamageAvg = ptr(9), ptr(12)
	st := &top.Profile.Stats
	st.AccuracyHead, st.ReactionTimeMs, st.Preaim, st.SprayAccuracy = ptr(25), ptr(450), ptr(7), ptr(45)
	st.CounterStrafingGoodShotsRatio, st.TradeKillsSuccessPercentage, st.FlashbangHitFriendPerFlashbang, st.FlashbangLeadingToKill = ptr(100), ptr(60), ptr(0), ptr(12)
	top.Profile.Winrate, top.Streak, top.Form = ptr(0.7), 5, []string{"win"}
	s := scores(pack...)
	if math.Abs(s["top"].Base-100) > 1e-9 {
		t.Fatalf("tudo no topo devia dar base 100; veio %v", s["top"].Base)
	}
	if s["top"].Better == 0 || *s["top"].Value != stats.MaxScore {
		t.Errorf("topo com bônus trava em %v; veio %v (bônus %v)", stats.MaxScore, *s["top"].Value, s["top"].Bonus)
	}
	// Tudo no fundo e sem Premier, mesmo com uma linha melhor que a média: fica no mínimo.
	low := &stats.Player{ID: "low", KD: ptr(3), Profile: &leetify.Profile{TotalMatches: 3, Ranks: leetify.Ranks{Leetify: ptr(-9)}, Rating: leetify.Rating{Aim: ptr(0)}}}
	other := &stats.Player{ID: "o", KD: ptr(1), Profile: &leetify.Profile{TotalMatches: 3}}
	sl := scores(low, other)["low"]
	if sl.Better != 1 || *sl.Value != stats.MinScore {
		t.Errorf("fundo com bônus fica em %v; veio %v (linhas %d)", stats.MinScore, *sl.Value, sl.Better)
	}
}

func TestViewBonusMatchesProfile(t *testing.T) {
	v, _ := view(t)
	any := false
	for _, p := range v.Available() {
		n := stats.CountBetter(stats.CompareToPack(p, v.Available()))
		if p.Score == nil || p.Score.Better != n {
			t.Errorf("%s: o perfil marca %d linhas, a nota contou %v", p.Name, n, p.Score)
		}
		if n > 0 {
			any = true
			if p.Score.Bonus != float64(n)*stats.BetterBonus {
				t.Errorf("%s: bônus %v para %d linhas", p.Name, p.Score.Bonus, n)
			}
		}
	}
	if !any {
		t.Error("os dados falsos deviam ter alguém melhor que a média")
	}
}

// Regra: quem tem "fora_do_ranking" no friends.json continua com perfil e com nota própria (para
// o perfil e o mix, contra a média da matilha ranqueada), mas sem posição, sem entrar em nenhum
// rank, nem na dupla do momento, nem no alfa do mapa, nem na média da matilha: a nota dos outros
// é a mesma que sairia sem ele na lista.
func TestForaDoRanking(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	snap := fake.New(now).Snapshot(now)
	var rest []friends.Friend
	for i := range snap.Friends {
		if snap.Friends[i].Steam64ID == fake.ID(1) {
			snap.Friends[i].ForaDoRanking = true
			continue
		}
		rest = append(rest, snap.Friends[i])
	}
	v := stats.Build(snap, now)
	a := v.ByID[fake.ID(1)]
	if a == nil || !a.Unranked || !a.Available() || a.ScoreValue() == nil || a.Position != 0 {
		t.Fatalf("Alfa fora do ranking: queria perfil com nota própria e sem posição; veio %+v", a)
	}
	if want := stats.ScoreOutside([]*stats.Player{a}, v.Ranked())[a.ID]; *a.ScoreValue() != *want.Value {
		t.Errorf("nota do Alfa %v, queria a da fórmula contra a matilha ranqueada %v", *a.ScoreValue(), *want.Value)
	}
	if slices.Contains(v.Ranked(), a) || !slices.Contains(v.Available(), a) {
		t.Error("fora do ranking sai de Ranked, mas continua em Available (tem dados do Leetify)")
	}
	for _, r := range v.Rankings {
		for _, e := range r.Entries {
			if e.ID == a.ID {
				t.Errorf("Alfa apareceu no rank %s", r.Def.ID)
			}
		}
	}
	if d := v.BestDuo(1); d != nil && (d.A == a.ID || d.B == a.ID) {
		t.Errorf("Alfa na dupla do momento: %+v", d)
	}
	for _, m := range v.Maps {
		if m.Best == a.ID {
			t.Errorf("Alfa é o alfa de %s", m.Map)
		}
	}
	if b := v.ByID[fake.ID(2)]; b.Position != 1 {
		t.Errorf("sem o Alfa, o Bravo lidera; posição %d", b.Position)
	}
	// A média da matilha é sem ele.
	snap2 := fake.New(now).Snapshot(now)
	snap2.Friends = rest
	v2 := stats.Build(snap2, now)
	for _, p := range v2.Ranked() {
		got, want := v.ByID[p.ID].ScoreValue(), p.ScoreValue()
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("%s: nota %v com o Alfa fora do ranking, %v sem ele na lista", p.Name, got, want)
		}
	}
}
