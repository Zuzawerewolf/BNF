package stats_test

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// kills monta partidas da mais nova (índice 0) para a mais antiga, uma por hora, com as kills dadas.
func killsSeq(now time.Time, ks ...int) []store.PlayerMatch {
	out := make([]store.PlayerMatch, len(ks))
	for i, k := range ks {
		out[i] = store.PlayerMatch{ID: fmt.Sprintf("m%02d", i), FinishedAt: now.Add(-time.Duration(i+1) * time.Hour), Kills: k, Rounds: 20}
	}
	return out
}

// Regra: 3 kills ou menos numa partida dispara a punição; 4 não. Ela dura PunishMatches partidas.
func TestPunishTrigger(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	if p := stats.PunishOf(killsSeq(now, 4, 10, 20), nil); p != nil {
		t.Errorf("4 kills não pune; veio %+v", p)
	}
	p := stats.PunishOf(killsSeq(now, 3, 10, 20), nil)
	if p == nil || p.MatchID != "m00" || p.Kills != 3 || p.Left != stats.PunishMatches {
		t.Fatalf("3 kills na última partida: queria punição com %d partidas pela frente; veio %+v", stats.PunishMatches, p)
	}
	// Três partidas depois da partida ruim: faltam PunishMatches − 3.
	if p := stats.PunishOf(killsSeq(now, 15, 12, 9, 0, 20), nil); p == nil || p.MatchID != "m03" || p.Left != stats.PunishMatches-3 {
		t.Errorf("três partidas depois: queria faltam %d; veio %+v", stats.PunishMatches-3, p)
	}
	// Partida curta (menos de PunishMinRounds rounds) não dispara, mas conta na punição de antes.
	short := killsSeq(now, 2, 20, 3)
	short[0].Rounds = stats.PunishMinRounds - 1
	if p := stats.PunishOf(short[:1], nil); p != nil {
		t.Errorf("%d rounds com 2 kills não pune; veio %+v", stats.PunishMinRounds-1, p)
	}
	if p := stats.PunishOf(short, nil); p == nil || p.MatchID != "m02" || p.Left != stats.PunishMatches-2 {
		t.Errorf("a partida curta conta na contagem da punição de antes; queria m02 com %d, veio %+v", stats.PunishMatches-2, p)
	}
	six := killsSeq(now, 3)
	six[0].Rounds = stats.PunishMinRounds
	if p := stats.PunishOf(six, nil); p == nil || p.Left != stats.PunishMatches {
		t.Errorf("%d rounds com 3 kills pune; veio %+v", stats.PunishMinRounds, p)
	}
	// Partida sem rounds é falta de dado: não dispara nem conta.
	ms := killsSeq(now, 0, 15, 2)
	ms[0].Rounds = 0
	if p := stats.PunishOf(ms, nil); p == nil || p.MatchID != "m02" || p.Left != stats.PunishMatches-1 {
		t.Errorf("partida sem rounds devia ficar de fora; veio %+v", p)
	}
}

// Regra: a punição dura PunishMatches partidas e acaba na partida seguinte.
func TestPunishLastsPunishMatches(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	ks := make([]int, stats.PunishMatches)
	for i := range ks {
		ks[i] = 20
	}
	if p := stats.PunishOf(killsSeq(now, append(ks[:stats.PunishMatches-1:stats.PunishMatches-1], 1)...), nil); p == nil || p.Left != 1 {
		t.Errorf("com %d partidas depois, falta 1; veio %+v", stats.PunishMatches-1, p)
	}
	if p := stats.PunishOf(killsSeq(now, append(ks, 1)...), nil); p != nil {
		t.Errorf("com %d partidas depois, a punição acabou; veio %+v", stats.PunishMatches, p)
	}
}

// Regra: outra partida ruim no meio da punição não acumula; a contagem recomeça dela.
func TestPunishRenews(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	p := stats.PunishOf(killsSeq(now, 20, 2, 20, 20, 1, 20), nil)
	if p == nil || p.MatchID != "m01" || p.Left != stats.PunishMatches-1 {
		t.Fatalf("a partida ruim mais nova manda: queria m01 com %d; veio %+v", stats.PunishMatches-1, p)
	}
	now2 := now
	v := buildWith(t, now2, func(w *fake.World) {
		w.AddGame(now2, fake.Game{ID: "ruim-velha", Map: "de_nuke", Source: "matchmaking", Ago: 50 * time.Minute, Mine: 5, Them: 13, Team: []int{2}, Kills: map[int]int{2: 1}})
		w.AddGame(now2, fake.Game{ID: "ruim-nova", Map: "de_nuke", Source: "matchmaking", Ago: 40 * time.Minute, Mine: 5, Them: 13, Team: []int{2}, Kills: map[int]int{2: 3}})
	}, nil)
	s := v.ByID[fake.ID(2)].Score
	if s.Punish == nil || s.Punish.MatchID != "ruim-nova" || s.Punish.Left != stats.PunishMatches {
		t.Fatalf("duas partidas ruins: queria a mais nova com %d partidas; veio %+v", stats.PunishMatches, s.Punish)
	}
	if got := s.Pre + s.Rating4Bonus + s.TopBonus - stats.PunishPoints; math.Abs(clamp(got)-*s.Value) > 1e-9 {
		t.Errorf("punição acumulou? nota %v, queria %v (só um −%v)", *s.Value, clamp(got), stats.PunishPoints)
	}
}

// Regra: partida com cheater fica fora da punição, como gatilho e na contagem.
func TestPunishIgnoresCheaterMatches(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	add := func(w *fake.World) {
		w.AddGame(now, fake.Game{ID: "ruim", Map: "de_nuke", Source: "matchmaking", Ago: 55 * time.Minute, Mine: 5, Them: 13, Team: []int{3}, Kills: map[int]int{3: 2}})
		w.AddGame(now, fake.Game{ID: "depois-1", Map: "de_nuke", Source: "matchmaking", Ago: 50 * time.Minute, Mine: 13, Them: 5, Team: []int{3}, Kills: map[int]int{3: 20}})
		w.AddGame(now, fake.Game{ID: "depois-2", Map: "de_nuke", Source: "matchmaking", Ago: 45 * time.Minute, Mine: 13, Them: 5, Team: []int{3}, Kills: map[int]int{3: 20}})
	}
	v := buildWith(t, now, add, nil)
	if p := v.ByID[fake.ID(3)].Score.Punish; p == nil || p.Left != stats.PunishMatches-2 {
		t.Fatalf("sem marca: queria faltam %d; veio %+v", stats.PunishMatches-2, p)
	}
	// Uma partida depois da ruim teve cheater: não conta, então falta uma a mais.
	v = buildWith(t, now, add, map[string]store.Mark{"depois-1": {By: "Zuza", At: now}})
	if p := v.ByID[fake.ID(3)].Score.Punish; p == nil || p.Left != stats.PunishMatches-1 {
		t.Errorf("partida com cheater depois da ruim não conta; queria faltam %d, veio %+v", stats.PunishMatches-1, p)
	}
	// A própria partida ruim teve cheater: não pune.
	v = buildWith(t, now, add, map[string]store.Mark{"ruim": {By: "Zuza", At: now}})
	if p := v.ByID[fake.ID(3)].Score.Punish; p != nil {
		t.Errorf("partida ruim com cheater não pune; veio %+v", p)
	}
}

// Regra: Leetify Rating ≥ 4.0 no Partida a Partida dá 1.5 para sempre: a conquista sai em NewRating4
// para ser gravada, e a gravada vale mesmo sem a partida na janela.
func TestRating4Permanent(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	hot := func(w *fake.World) {
		for i := range stats.LeetifyMin {
			w.AddGame(now, fake.Game{ID: fmt.Sprintf("hot-%d", i), Map: "de_ancient", Source: "matchmaking", Ago: time.Duration(100+i) * time.Hour,
				Mine: 13, Them: 2, Team: []int{4}, Kills: map[int]int{4: 60}})
		}
	}
	v := buildWith(t, now, hot, nil)
	r, ok := v.NewRating4[fake.ID(4)]
	if !ok || r.Value < stats.Rating4Min || r.Match == "" || r.At.IsZero() {
		t.Fatalf("série acima de %.1f devia virar conquista nova; veio %+v", stats.Rating4Min, v.NewRating4)
	}
	if s := v.ByID[fake.ID(4)].Score; s.Rating4 == nil || s.Rating4Bonus != stats.Rating4Bonus {
		t.Errorf("Delta sem o bônus permanente: %+v", s)
	}
	if len(v.NewRating4) != 1 {
		t.Errorf("só o Delta chegou a %.1f; NewRating4 = %+v", stats.Rating4Min, v.NewRating4)
	}

	// Gravada e de volta pelo arquivo: vale sem as partidas, e não aparece como nova.
	book, err := store.OpenRating4(t.TempDir() + "/rating4.json")
	if err != nil {
		t.Fatal(err)
	}
	if added, err := book.Add(v.NewRating4); err != nil || !added {
		t.Fatalf("gravar: %v %v", added, err)
	}
	snap := fake.New(now).Snapshot(now)
	snap.Rating4 = book.Snapshot()
	v2 := stats.Build(snap, now)
	s := v2.ByID[fake.ID(4)].Score
	if s.Rating4 == nil || !s.Rating4.At.Equal(r.At) || s.Rating4Bonus != stats.Rating4Bonus {
		t.Errorf("depois que a partida sai da janela o bônus continua; veio %+v", s.Rating4)
	}
	if len(v2.NewRating4) != 0 {
		t.Errorf("conquista gravada não é nova: %+v", v2.NewRating4)
	}
	if got := s.Pre + s.Rating4Bonus + s.TopBonus - s.PunishPts(); math.Abs(clamp(got)-*s.Value) > 1e-9 {
		t.Errorf("nota %v, queria %v", *s.Value, clamp(got))
	}
}

// rank monta um ranking já em ordem, com "id:valor".
func rank(id string, rows ...any) stats.Ranking {
	r := stats.Ranking{Def: stats.RankingDef{ID: id, Title: id, Desc: true}}
	for i := 0; i < len(rows); i += 2 {
		r.Entries = append(r.Entries, stats.RankingEntry{ID: rows[i].(string), Value: rows[i+1].(float64)})
	}
	return r
}

// Regra: o TOP 5 de cada rank que dá bônus soma 0.3, sem teto; os ranks de fora não contam.
func TestTopsOf(t *testing.T) {
	rs := []stats.Ranking{
		rank("aim", "a", 90.0, "b", 80.0, "c", 70.0, "d", 60.0, "e", 50.0, "f", 40.0),
		rank("adr", "f", 100.0, "a", 90.0),
	}
	for id := range stats.NoTopBonus {
		rs = append(rs, rank(id, "z", 9.0, "a", 1.0))
	}
	tops := stats.TopsOf(rs)
	if len(tops["a"]) != 2 || tops["a"][0].Pos != 1 || tops["a"][1].Pos != 2 {
		t.Errorf("a: queria Aim 1º e ADR 2º; veio %+v", tops["a"])
	}
	if len(tops["f"]) != 1 || tops["f"][0].ID != "adr" {
		t.Errorf("f é 6º em Aim (fora) e 1º em ADR; veio %+v", tops["f"])
	}
	if len(tops["z"]) != 0 {
		t.Errorf("z só está nos ranks sem bônus; veio %+v", tops["z"])
	}
	for _, id := range []string{"nota", "winrate", "flash_friend", "week", "anos", "kd_steam", "hs_steam"} {
		if !stats.NoTopBonus[id] {
			t.Errorf("o rank %s não dá bônus", id)
		}
	}
}

// Regra: empate divide a posição, como no perfil: quem empata com o 5º também é TOP 5, e o
// desempate da lista (Leetify Rating, nome) não tira o bônus.
func TestTopsOfTies(t *testing.T) {
	tops := stats.TopsOf([]stats.Ranking{rank("aim", "a", 90.0, "b", 90.0, "c", 80.0, "d", 70.0, "e", 60.0, "f", 60.0, "g", 60.0, "h", 50.0)})
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		if len(tops[id]) != 1 {
			t.Errorf("%s está no TOP 5 (empates dividem a posição); veio %+v", id, tops[id])
		}
	}
	if tops["b"][0].Pos != 1 || tops["c"][0].Pos != 3 || tops["g"][0].Pos != 5 {
		t.Errorf("posições divididas: b %+v, c %+v, g %+v", tops["b"], tops["c"], tops["g"])
	}
	if len(tops["h"]) != 0 {
		t.Errorf("h é 8º; veio %+v", tops["h"])
	}
}

// Regra: em rank de contagem, 0 é "não fez" e não dá bônus; rank com menos de 5 pessoas (FACEIT
// com 2) só dá bônus a quem tem o número.
func TestTopsOfZerosAndShortRanks(t *testing.T) {
	tops := stats.TopsOf([]stats.Ranking{
		rank("aces", "a", 2.0, "b", 0.0, "c", 0.0),
		rank("horas2w", "c", 12.5, "a", 0.0),
		rank("faceit", "d", 1997.0, "e", 1841.0),
		rank("clutch", "b", 0.0, "c", -0.1),
	})
	if len(tops["a"]) != 1 || tops["a"][0].ID != "aces" {
		t.Errorf("a: só Aces (2); 0 h em 2 semanas não conta; veio %+v", tops["a"])
	}
	if len(tops["b"]) != 1 || tops["b"][0].ID != "clutch" {
		t.Errorf("b: 0 Aces não conta, mas 0 de Clutch é número de verdade; veio %+v", tops["b"])
	}
	if len(tops["d"]) != 1 || len(tops["e"]) != 1 || len(tops) != 5 {
		t.Errorf("FACEIT com 2: só os dois ganham; veio %+v", tops)
	}
}

// Regra: na view, o bônus de TOP 5 sai dos mesmos ranks de /ranks, a nota final é a da conta e o
// ranking da Nota do Grupo usa ela; a nota de antes dos ajustes não muda com eles (sem cascata).
func TestNota12InView(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	v := buildWith(t, now, func(w *fake.World) {
		w.AddGame(now, fake.Game{ID: "ruim", Map: "de_nuke", Source: "matchmaking", Ago: 45 * time.Minute, Mine: 5, Them: 13, Team: []int{1}, Kills: map[int]int{1: 0}})
	}, nil)
	want := map[string]int{}
	for _, r := range v.Rankings {
		if stats.NoTopBonus[r.Def.ID] {
			continue
		}
		for _, e := range r.Entries {
			better := 0
			for _, o := range r.Entries {
				if (r.Def.Desc && o.Value > e.Value) || (!r.Def.Desc && o.Value < e.Value) {
					better++
				}
			}
			if better < stats.RankTopN && !(stats.ZeroIsNone[r.Def.ID] && e.Value == 0) {
				want[e.ID]++
			}
		}
	}
	pre := stats.ComputeScores(v.Ranked())
	for _, p := range v.Ranked() {
		s := p.Score
		if len(s.Tops) != want[p.ID] || math.Abs(s.TopBonus-stats.RankTopBonus*float64(want[p.ID])) > 1e-9 {
			t.Errorf("%s: %d ranks no TOP 5 (bônus %v), queria %d", p.Name, len(s.Tops), s.TopBonus, want[p.ID])
		}
		if s.Pre != *pre[p.ID].Value {
			t.Errorf("%s: nota antes dos ajustes %v, a fórmula dá %v", p.Name, s.Pre, *pre[p.ID].Value)
		}
		if got := clamp(s.Pre + s.Rating4Bonus + s.TopBonus - s.PunishPts()); math.Abs(got-*s.Value) > 1e-9 {
			t.Errorf("%s: nota %v, queria %v", p.Name, *s.Value, got)
		}
	}
	if s := v.ByID[fake.ID(1)].Score; s.Punish == nil || s.Punish.Left != stats.PunishMatches {
		t.Errorf("Alfa fez 0 kills na última: queria punição; veio %+v", s.Punish)
	}
	r := v.Ranking("nota")
	for i := 1; i < len(r.Entries); i++ {
		if r.Entries[i].Value > r.Entries[i-1].Value {
			t.Errorf("ranking da nota fora de ordem: %v", r.Entries)
		}
	}
	for i, e := range r.Entries {
		if e.Value != *v.ByID[e.ID].ScoreValue() || v.ByID[e.ID].Position != i+1 {
			t.Errorf("ranking da nota com valor ou posição velha: %+v", e)
		}
	}
}

// Regra: quem está fora do ranking não entra em rank nenhum e não ganha bônus de TOP 5.
func TestNota12Unranked(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	snap := fake.New(now).Snapshot(now)
	for i := range snap.Friends {
		if snap.Friends[i].Steam64ID == fake.ID(1) {
			snap.Friends[i].ForaDoRanking = true
		}
	}
	v := stats.Build(snap, now)
	if s := v.ByID[fake.ID(1)].Score; s == nil || len(s.Tops) != 0 || s.TopBonus != 0 || !s.Adjusted {
		t.Errorf("fora do ranking sem bônus de TOP 5; veio %+v", s)
	}
}

func clamp(v float64) float64 {
	return math.Round(math.Max(stats.MinScore, math.Min(stats.MaxScore, v))*10) / 10
}

func buildWith(t *testing.T, now time.Time, mut func(*fake.World), marks map[string]store.Mark) *stats.View {
	t.Helper()
	w := fake.New(now)
	if mut != nil {
		mut(w)
	}
	snap := w.Snapshot(now)
	snap.Cheaters = marks
	return stats.Build(snap, now)
}

// Regra: Wingman não dispara a punição (só 5x5), mas conta nas partidas de quem já está punido.
func TestPunishWingman(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	ms := killsSeq(now, 1, 20, 2)
	ms[0].DataSource = "matchmaking_wingman"
	if p := stats.PunishOf(ms[:1], nil); p != nil {
		t.Errorf("Wingman com 1 kill não pune; veio %+v", p)
	}
	if p := stats.PunishOf(ms, nil); p == nil || p.MatchID != "m02" || p.Left != stats.PunishMatches-2 {
		t.Errorf("o Wingman conta na punição de antes; queria m02 com %d, veio %+v", stats.PunishMatches-2, p)
	}
}

// Regra: partida nova com a detecção de cheater pendente não dispara a punição até a detecção ter
// o que precisa ou passar PunishHold; aí dispara.
func TestPunishWaitsDetection(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	game := func(ago time.Duration) func(*fake.World) {
		return func(w *fake.World) {
			w.AddGame(now, fake.Game{ID: "ruim", Map: "de_nuke", Source: "matchmaking", Ago: ago, Mine: 5, Them: 13, Team: []int{3}, Kills: map[int]int{3: 1}})
		}
	}
	build := func(ago time.Duration, board bool) *stats.Punish {
		w := fake.New(now)
		game(ago)(w)
		snap := w.Snapshot(now)
		if board {
			snap.Boards = map[string]store.MatchBoard{"ruim": {ID: "ruim", Players: []store.BoardPlayer{{ID: fake.ID(3)}, {ID: "76561190000000999", AimRead: true}}}}
		}
		return stats.Build(snap, now).ByID[fake.ID(3)].Score.Punish
	}
	if p := build(10*time.Minute, false); p != nil {
		t.Errorf("10 min e sem a partida completa: a detecção ainda pode tirar a partida; veio %+v", p)
	}
	if p := build(10*time.Minute, true); p == nil {
		t.Error("10 min com a detecção pronta: pune")
	}
	if p := build(stats.PunishHold+time.Minute, false); p == nil {
		t.Errorf("passado o prazo de %v, pune do jeito que estiver", stats.PunishHold)
	}
}

// Regra: o ponto ≥ 4.0 só é gravado com a partida assentada há Rating4Settle; antes disso o bônus
// vale pela série, sem gravar.
func TestRating4WaitsBeforeSaving(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	hot := func(from time.Duration) func(*fake.World) {
		return func(w *fake.World) {
			for i := range stats.LeetifyMin {
				w.AddGame(now, fake.Game{ID: fmt.Sprintf("hot-%d", i), Map: "de_ancient", Source: "matchmaking", Ago: from + time.Duration(stats.LeetifyMin-1-i)*time.Minute,
					Mine: 13, Them: 2, Team: []int{4}, Kills: map[int]int{4: 60}})
			}
		}
	}
	v := buildWith(t, now, hot(2*time.Hour), nil)
	if s := v.ByID[fake.ID(4)].Score; s.Rating4 == nil || s.Rating4Bonus != stats.Rating4Bonus {
		t.Errorf("com a série acima de %.1f o bônus já vale; veio %+v", stats.Rating4Min, s.Rating4)
	}
	if len(v.NewRating4) != 0 {
		t.Errorf("partida de 2 h atrás ainda pode ser marcada: não grava; veio %+v", v.NewRating4)
	}
	v = buildWith(t, now, hot(stats.Rating4Settle+time.Hour), nil)
	if _, ok := v.NewRating4[fake.ID(4)]; !ok {
		t.Errorf("partida de mais de %v: grava; veio %+v", stats.Rating4Settle, v.NewRating4)
	}
}

// Regra: bônus e punição não entram nas médias da fórmula. Bravo leva −5 (uma partida vira 1 kill,
// as kills vão para outra, então K/D, HLTV e o resto ficam iguais) e Charlie ganha o permanente: a
// nota antes dos ajustes de todo mundo não muda, nem o bônus de TOP 5 dos outros.
func TestNota12NoCascade(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	base := stats.Build(fake.New(now).Snapshot(now), now)
	snap := fake.New(now).Snapshot(now)
	ms := snap.Entries[fake.ID(2)].Matches
	ms[1].Kills += ms[0].Kills - 1
	ms[0].Kills = 1
	snap.Rating4 = map[string]store.Rating4{fake.ID(3): {At: now.Add(-48 * time.Hour), Value: 4.2}}
	v := stats.Build(snap, now)
	if v.ByID[fake.ID(2)].Score.Punish == nil || v.ByID[fake.ID(3)].Score.Rating4 == nil {
		t.Fatal("o teste precisa do Bravo punido e do Charlie com o permanente")
	}
	for _, p := range base.Ranked() {
		got := v.ByID[p.ID].Score
		if got.Pre != p.Score.Pre {
			t.Errorf("%s: nota antes dos ajustes mudou de %v para %v", p.Name, p.Score.Pre, got.Pre)
		}
		if p.ID != fake.ID(2) && got.TopBonus != p.Score.TopBonus {
			t.Errorf("%s: bônus de TOP 5 mudou de %v para %v", p.Name, p.Score.TopBonus, got.TopBonus)
		}
	}
}
