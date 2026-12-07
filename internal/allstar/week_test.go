package allstar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPlayScoreIgnoresRecordingBonus(t *testing.T) {
	gotv := playScore([]struct {
		Key   string  `json:"key"`
		Score float64 `json:"score"`
	}{
		{Key: "kill count", Score: 160},
		{Key: "headshots", Score: 7},
		{Key: "gameMode", Score: 20},
		{Key: "creator-card", Score: 1},
	})
	clutch := playScore([]struct {
		Key   string  `json:"key"`
		Score float64 `json:"score"`
	}{
		{Key: "kill count", Score: 160},
		{Key: "situational", Score: 12},
		{Key: "situational", Score: 1},
		{Key: "headshots", Score: 3},
		{Key: "weapons", Score: 2},
	})
	if gotv != 167 || clutch != 176 {
		t.Fatalf("gotv %v clutch %v", gotv, clutch)
	}
}

func TestPickWeekPrefersThePlayAndTheFirstTie(t *testing.T) {
	from := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 10, 18, 4, 0, 0, 0, time.UTC)
	old := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	clips := []Clip{
		{ID: "gotv", Play: 167, CreatedAt: to.Add(-time.Hour), URL: "https://media2.allstar.gg/a.mp4"},
		{ID: "clutch", Play: 176, CreatedAt: to.Add(-2 * time.Hour), URL: "https://media2.allstar.gg/b.mp4"},
		{ID: "fora", Play: 300, CreatedAt: old, URL: "https://media2.allstar.gg/c.mp4"},
		{ID: "zero", Play: 0, CreatedAt: to, URL: "https://media2.allstar.gg/d.mp4"},
	}
	got := PickWeek(clips, from, to)
	if got == nil || got.ID != "clutch" {
		t.Fatalf("vencedor %+v", got)
	}
	tie := []Clip{
		{ID: "b", Play: 100, CreatedAt: to.Add(-time.Hour), URL: "https://media2.allstar.gg/b.mp4"},
		{ID: "a", Play: 100, CreatedAt: to.Add(-2 * time.Hour), URL: "https://media2.allstar.gg/a.mp4"},
	}
	if got := PickWeek(tie, from, to); got.ID != "a" {
		t.Fatalf("empate ficou com %s", got.ID)
	}
}

func TestWindowRecedesToTheLastClip(t *testing.T) {
	now := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	newest := time.Date(2026, 10, 18, 4, 0, 0, 0, time.UTC)
	from, to := Window(newest, now)
	if !to.Equal(newest) || from != newest.Add(-WeekSpan) {
		t.Fatalf("janela %s %s", from, to)
	}
	fresh := now.Add(-2 * 24 * time.Hour)
	from, to = Window(fresh, now)
	if !to.Equal(now) || from != now.Add(-WeekSpan) {
		t.Fatalf("janela recente %s %s", from, to)
	}
}

func TestWeekClient(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			w.Write([]byte(`{"data":{"clipsNew":{"nodes":[{"id":"new","title":"Ace","views":1,"duration":20,"url":"https://media2.allstar.gg/a.mp4","thumbnailUrl":"https://media2.allstar.gg/a.jpg","playerGameIdentifier":"76561198000000001","createdAt":"2026-10-18T04:00:00Z","scoreBreakdown":[{"key":"kill count","score":160}]}],"pageInfo":{"hasNextPage":false}}}}`))
			return
		}
		w.Write([]byte(`{"data":{"clipsNew":{"nodes":[
			{"id":"gotv","title":"4K","views":90,"duration":20,"url":"https://media2.allstar.gg/g.mp4","thumbnailUrl":"https://media2.allstar.gg/g.jpg","playerGameIdentifier":"76561198000000002","createdAt":"2026-10-17T04:00:00Z","scoreBreakdown":[{"key":"kill count","score":160},{"key":"gameMode","score":20}]},
			{"id":"clutch","title":"1v4","views":1,"duration":20,"url":"https://media2.allstar.gg/c.mp4","thumbnailUrl":"https://media2.allstar.gg/c.jpg","playerGameIdentifier":"76561198000000001","createdAt":"2026-10-16T04:00:00Z","scoreBreakdown":[{"key":"kill count","score":160},{"key":"situational","score":12}]}
		],"pageInfo":{"hasNextPage":false}}}}`))
	}))
	defer srv.Close()
	c := NewClient()
	c.Endpoint = srv.URL
	got, err := c.Week(context.Background(), []string{"76561198000000001"}, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Clip.ID != "clutch" || got.Clip.Play != 172 {
		t.Fatalf("%+v", got)
	}
}
