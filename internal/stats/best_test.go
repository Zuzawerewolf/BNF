package stats

import (
	"fmt"
	"testing"
	"time"
)

func bestFeed(base time.Time) func(id string, ago int, source string, ps ...FeedPlayer) FeedItem {
	return func(id string, ago int, source string, ps ...FeedPlayer) FeedItem {
		return FeedItem{MatchID: id, At: base.Add(-time.Duration(ago) * time.Hour), Map: "de_mirage", DataSource: source,
			Outcome: "win", MyScore: 13, TheirScore: 7, Players: ps}
	}
}

func bp(id string, r float64) FeedPlayer { return FeedPlayer{ID: id, Rating: fp(r)} }

func TestBestMatchesOnePerPlayerAndOrder(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	mk := bestFeed(now)
	feed := []FeedItem{
		mk("m1", 1, "matchmaking", bp("a", 0.10), bp("b", 0.05)),
		mk("m2", 2, "matchmaking", bp("a", 0.30), bp("c", 0.20)), // melhor de A
		mk("m3", 3, "matchmaking", bp("a", 0.25), bp("b", 0.12)),
	}
	got := BestMatches(feed, 150, 3)
	if len(got) != 3 {
		t.Fatalf("%d lugares, queria 3", len(got))
	}
	want := []struct {
		id, match string
		r         float64
	}{{"a", "m2", 0.30}, {"c", "m2", 0.20}, {"b", "m3", 0.12}}
	for i, w := range want {
		if got[i].PlayerID != w.id || got[i].MatchID != w.match || *got[i].Rating != w.r {
			t.Errorf("lugar %d: %s em %s (%.2f), queria %s em %s (%.2f)", i+1, got[i].PlayerID, got[i].MatchID, *got[i].Rating, w.id, w.match, w.r)
		}
	}
	if got[0].Map != "de_mirage" || got[0].MyScore != 13 || got[0].TheirScore != 7 || got[0].At.IsZero() {
		t.Errorf("faltou mapa, placar ou data: %+v", got[0])
	}
}

func TestBestMatchesSkipsWingmanAndMissingRating(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	mk := bestFeed(now)
	feed := []FeedItem{
		mk("w", 1, "matchmaking_wingman", bp("a", 0.90), bp("b", 0.80)),
		mk("m1", 2, "matchmaking", bp("a", 0.10), FeedPlayer{ID: "b"}),
	}
	got := BestMatches(feed, 150, 3)
	if len(got) != 1 || got[0].PlayerID != "a" || got[0].MatchID != "m1" {
		t.Fatalf("Wingman e rating vazio têm que ficar de fora: %+v", got)
	}
	// Wingman come a vaga da janela: é uma das partidas registradas.
	if got := BestMatches(feed, 1, 3); len(got) != 0 {
		t.Errorf("janela de 1 só enxerga o Wingman, o pódio devia ficar vazio: %+v", got)
	}
}

func TestBestMatchesWindow(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	mk := bestFeed(now)
	var feed []FeedItem
	// A partida mais antiga (a 150ª + 1) tem o melhor rating de todos, mas está fora da janela.
	feed = append(feed, mk("velha", BestWindow+1, "matchmaking", bp("z", 0.99)))
	for i := 0; i < BestWindow; i++ {
		feed = append(feed, mk(fmt.Sprintf("p%03d", i), i, "matchmaking", bp(fmt.Sprintf("j%03d", i), 0.01+float64(i)/1000)))
	}
	got := (&View{Feed: feed}).BestMatches(3)
	if len(got) != 3 {
		t.Fatalf("%d lugares, queria 3", len(got))
	}
	for _, g := range got {
		if g.PlayerID == "z" {
			t.Fatal("partida fora das últimas 150 entrou no pódio")
		}
	}
	// A janela olha a data, não a ordem em que o feed chegou.
	if got[0].MatchID != fmt.Sprintf("p%03d", BestWindow-1) {
		t.Errorf("1º lugar %s, queria a partida de rating mais alto dentro da janela", got[0].MatchID)
	}
}

func TestBestMatchesSameMatchTwoScoreViews(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	mk := bestFeed(now)
	a := mk("m", 1, "matchmaking", bp("a", 0.4))
	b := mk("m", 1, "matchmaking", bp("b", 0.3))
	b.MyScore, b.TheirScore = 7, 13
	got := BestMatches([]FeedItem{a, b}, 1, 3)
	if len(got) != 2 {
		t.Fatalf("as duas visões da mesma partida contam como uma só na janela: %+v", got)
	}
}

func TestBestMatchesEmpty(t *testing.T) {
	if got := BestMatches(nil, 150, 3); len(got) != 0 {
		t.Errorf("sem feed, sem pódio: %+v", got)
	}
	if got := BestMatches([]FeedItem{{MatchID: "x"}}, 0, 3); got != nil {
		t.Errorf("janela zero: %+v", got)
	}
}
