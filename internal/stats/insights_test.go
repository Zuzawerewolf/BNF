package stats

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/store"
)

func fp(v float64) *float64 { return &v }

func pm(id string, at time.Time, outcome string, mine, theirs int) store.PlayerMatch {
	return store.PlayerMatch{ID: id, FinishedAt: at, Map: "de_mirage", DataSource: "matchmaking", Outcome: outcome, MyScore: mine, TheirScore: theirs,
		Kills: 20, Deaths: 10, Rounds: mine + theirs, Rating: fp(0.1)}
}

func TestBuildInsightsEmpty(t *testing.T) {
	if BuildInsights(nil) != nil {
		t.Fatal("sem partidas, sem insights")
	}
	var in *Insights
	if len(in.Last(10)) != 0 {
		t.Fatal("Last de nil não pode quebrar")
	}
}

func TestInsightsSeriesAndUnits(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 2, 30, 0, 0, time.UTC) // domingo 23h30 em Brasília
	a := pm("a", t0, "win", 13, 7)
	a.ReactionTime, a.AccuracyHead, a.Preaim, a.CounterStrafe = fp(0.5938), fp(0.2429), fp(12.2612), fp(0.9)
	b := pm("b", t0.Add(-48*time.Hour), "loss", 5, 13)
	b.Banned, b.Deaths = true, 0
	b.Rating = nil
	in := BuildInsights([]store.PlayerMatch{a, b}) // a mais nova primeiro, como o Trim entrega

	if in.Points[0].ID != "b" || in.Points[1].ID != "a" || in.Points[1].N != 1 {
		t.Fatalf("a série tem que vir da mais antiga para a mais nova: %+v", in.Points)
	}
	p := in.Points[1]
	if !p.Has[MReaction] || math.Abs(p.Vals[MReaction]-593.8) > 1e-9 {
		t.Fatalf("reação deve sair em ms: %v", p.Vals[MReaction])
	}
	if math.Abs(p.Vals[MHead]-24.29) > 1e-9 || math.Abs(p.Vals[MStrafe]-90) > 1e-9 || p.Vals[MPreaim] != 12.2612 {
		t.Fatalf("precisão deve sair em 0–100: %v %v", p.Vals[MHead], p.Vals[MStrafe])
	}
	if in.Points[0].Has[MRating] || in.Points[0].Has[MReaction] {
		t.Fatal("métrica ausente não pode virar zero")
	}
	if !in.Points[0].Has[MKD] || in.Points[0].Vals[MKD] != 20 {
		t.Fatalf("K/D sem mortes: %v", in.Points[0].Vals[MKD])
	}
	if in.Have[MRating] != 1 || in.Have[MReaction] != 1 {
		t.Fatalf("contagem por métrica: %v", in.Have)
	}
	if in.Heat[6][5].N != 1 || in.Days[6].N != 1 || in.Bands[5].N != 2 {
		t.Fatalf("domingo 23h30 BRT: %+v", in.Heat[6][5])
	}
	if in.Heat[4][5].N != 1 { // 48 h antes: sexta 04/12, 23h30 em Brasília
		t.Fatalf("sexta 23h30 BRT: %+v", in.Heat[4][5])
	}
	if in.Banned.Count != 1 || in.Banned.Total != 2 || in.Banned.With.N != 1 || in.Banned.Without.N != 1 || len(in.Banned.List) != 1 {
		t.Fatalf("banidos: %+v", in.Banned)
	}
}

func TestInsightsAggregateAndGroups(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	var ms []store.PlayerMatch
	for i := range 6 {
		m := pm(string(rune('a'+i)), t0.Add(time.Duration(i)*time.Hour), "win", 13, 5)
		m.Multi2k, m.Multi5k = 2, i%2
		if i%3 == 0 {
			m.Outcome, m.MyScore, m.TheirScore = "loss", 3, 13
		}
		if i == 5 {
			m.Map, m.DataSource = "de_nuke", "faceit"
		}
		ms = append(ms, m)
	}
	ms[0].Full, ms[0].HEThrown, ms[0].SmokeThrown, ms[0].FlashThrown = true, 3, 1, 4
	in := BuildInsights(ms)
	if in.All.N != 6 || in.All.Wins != 4 || in.All.Losses != 2 || in.All.Multi[1] != 12 || in.All.Multi[4] != 3 {
		t.Fatalf("soma: %+v", in.All)
	}
	if in.All.KD == nil || *in.All.KD != 2 || in.All.Rating == nil || math.Abs(*in.All.Rating-0.1) > 1e-9 {
		t.Fatalf("K/D e rating médios: %v %v", in.All.KD, in.All.Rating)
	}
	if in.All.Full != 1 || in.All.HE != 3 || in.All.Flash != 4 {
		t.Fatalf("granadas só das partidas com detalhes: %+v", in.All)
	}
	if len(in.Maps) != 2 || in.Maps[0].Key != "de_mirage" || in.Maps[0].N != 5 || in.Maps[1].Key != "de_nuke" {
		t.Fatalf("mapas: %+v", in.Maps)
	}
	if len(in.Modes) != 2 || in.Modes[0].Key != "matchmaking" {
		t.Fatalf("modos: %+v", in.Modes)
	}
	if in.Streaks.BestWin != 2 || in.Streaks.WorstRun != 1 {
		t.Fatalf("sequências: %+v", in.Streaks)
	}
	if got := len(in.Last(3)); got != 3 || in.Last(3)[2].ID != "f" {
		t.Fatalf("Last(3): %d", got)
	}
	if len(in.Last(0)) != 6 || len(in.Last(99)) != 6 {
		t.Fatal("Last(0) e Last(>n) devolvem tudo")
	}
	var z Agg
	if _, ok := z.WinRate(); ok {
		t.Fatal("grupo vazio não tem taxa de vitória")
	}
}

func TestMovingAvgAndSummarize(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	var ms []store.PlayerMatch
	for i := range 12 {
		m := pm(string(rune('a'+i)), t0.Add(time.Duration(i)*time.Hour), "win", 13, 5)
		m.Rating = fp(float64(i))
		ms = append(ms, m)
	}
	in := BuildInsights(ms)
	ma, has := MovingAvg(in.Points, MRating, 5)
	if has[3] || !has[4] || ma[4] != 2 || ma[11] != 9 {
		t.Fatalf("média móvel: %v %v", ma, has)
	}
	if _, h := MovingAvg(in.Points, MRating, 1); h[0] {
		t.Fatal("janela 1 não faz média móvel")
	}
	s := Summarize(in.Points, MRating, 5)
	if s.N != 12 || s.Avg != 5.5 || s.Best.ID != "l" || s.Worst.ID != "a" || s.Recent == nil || *s.Recent != 9 || *s.Prev != 4 {
		t.Fatalf("resumo: %+v best %v", s, s.Best)
	}
	// reação: menor é melhor
	for i := range ms {
		ms[i].ReactionTime = fp(0.5 + float64(i)/100)
	}
	r := Summarize(BuildInsights(ms).Points, MReaction, 0)
	if r.Best.ID != "a" || r.Worst.ID != "l" || r.Recent != nil {
		t.Fatalf("reação: %+v", r)
	}
	if e := Summarize(nil, MRating, 5); e.N != 0 || e.Best != nil {
		t.Fatal("resumo vazio")
	}
}

func TestLeetifyRatingFromRollingAverage(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	var ms []store.PlayerMatch
	for i := range 40 { // da mais nova (i = 0) para a mais velha
		m := pm(fmt.Sprintf("m%02d", i), t0.Add(-time.Duration(i)*time.Hour), "win", 13, 7)
		m.Rating = fp(0.05)
		if i >= 30 { // as 10 mais velhas valem 0,15
			m.Rating = fp(0.15)
		}
		ms = append(ms, m)
	}
	ms[5].DataSource = "matchmaking_wingman" // Wingman não conta na janela nem recebe valor
	ms[6].Rating = nil
	in := BuildInsights(ms)
	pts := in.Points
	if pts[0].ID != "m39" || pts[0].Has[MLeetify] {
		t.Fatalf("com menos de %d partidas na janela não há valor: %+v", LeetifyMin, pts[0].Has[MLeetify])
	}
	last := pts[len(pts)-1] // m00: 30 partidas válidas, pulando a Wingman (m05) e a sem rating (m06)
	if last.ID != "m00" || !last.Has[MLeetify] || math.Abs(last.Vals[MLeetify]-(28*0.05+2*0.15)/30*100) > 1e-9 {
		t.Fatalf("28 partidas de 0,05 e 2 de 0,15, vezes 100: %+v", last.Vals[MLeetify])
	}
	// a partida de Wingman não ganha valor próprio, e a variação por partida segue intacta
	for _, p := range pts {
		if p.ID == "m05" && (p.Has[MLeetify] || !p.Has[MRating] || p.Vals[MRating] != 0.05) {
			t.Fatalf("Wingman: %+v", p)
		}
	}
	if Metrics[MLeetify].Label != "Leetify Rating" || Metrics[MRating].Label != "Variação do Leetify Rating" || !Metrics[MLeetify].Ours {
		t.Fatalf("rótulos: %+v %+v", Metrics[MLeetify], Metrics[MRating])
	}
}
