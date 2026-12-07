package allstar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSelectCapsPerPlayerAndDropsOutsiders(t *testing.T) {
	allow := map[string]struct{}{"a": {}, "b": {}}
	var in []Clip
	for i := 0; i < 6; i++ {
		in = append(in, Clip{ID: string(rune('a'+i)) + "a", SteamID: "a", URL: "https://media2.allstar.gg/a.mp4"})
	}
	in = append(in,
		Clip{ID: "fora", SteamID: "z", URL: "https://media2.allstar.gg/z.mp4"},
		Clip{ID: "b1", SteamID: "b", URL: "https://media2.allstar.gg/b.mp4"},
		Clip{ID: "dup", SteamID: "b", URL: ""},
		Clip{ID: "b1", SteamID: "b", URL: "https://media2.allstar.gg/b.mp4"},
	)
	got := Select(in, allow)
	if len(got) != 5 {
		t.Fatalf("len = %d, queria 4 de a e 1 de b", len(got))
	}
	if got[0].SteamID != "a" || got[4].ID != "b1" {
		t.Fatalf("ordem: %+v", got)
	}
}

func TestBestPaginatesAndKeepsRoster(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			w.Write([]byte(`{"data":{"clipsNew":{"nodes":[
				{"id":"1","title":"Ace","views":3,"duration":20.2,"url":"https://media2.allstar.gg/a.mp4","thumbnailUrl":"https://media2.allstar.gg/a.jpg","playerGameIdentifier":"76561198000000001","createdAt":"2026-12-07T15:00:00.000Z"},
				{"id":"ruim","title":"x","views":1,"duration":10,"url":"http://media2.allstar.gg/a.mp4","thumbnailUrl":"https://media2.allstar.gg/a.jpg","playerGameIdentifier":"76561198000000001","createdAt":"2026-12-07T15:00:00Z"},
				{"id":"fora","title":"y","views":9,"duration":10,"url":"https://evil.example/a.mp4","thumbnailUrl":"https://evil.example/a.jpg","playerGameIdentifier":"76561198000000099","createdAt":"2026-12-07T15:00:00Z"}
			],"pageInfo":{"hasNextPage":true,"endCursor":"p2"}}}}`))
			return
		}
		w.Write([]byte(`{"data":{"clipsNew":{"nodes":[
			{"id":"2","title":"","views":1,"duration":11,"url":"https://media.allstar.gg/b.mp4","thumbnailUrl":"https://media.allstar.gg/b.jpg","playerGameIdentifier":"76561198000000002","createdAt":"2026-12-07T16:00:00Z"}
		],"pageInfo":{"hasNextPage":false,"endCursor":""}}}}`))
	}))
	defer srv.Close()

	c := NewClient()
	c.Endpoint = srv.URL
	got, err := c.Best(context.Background(), []string{"76561198000000001", "76561198000000002"})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("páginas = %d, queria 2", calls)
	}
	if len(got) != 2 || got[0].ID != "1" || got[0].Duration != 20 || got[1].Title != "Clip" {
		t.Fatalf("%+v", got)
	}
	if !strings.HasPrefix(got[1].URL, "https://media.allstar.gg/") {
		t.Fatalf("url %s", got[1].URL)
	}
}

func TestBestReportsGraphQLError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"errors":[{"message":"nope"}]}`))
	}))
	defer srv.Close()
	c := NewClient()
	c.Endpoint = srv.URL
	if _, err := c.Best(context.Background(), []string{"76561198000000001"}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v", err)
	}
}
