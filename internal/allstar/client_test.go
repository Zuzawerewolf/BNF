package allstar

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSelectCapsPerPlayerAndDropsOutsiders(t *testing.T) {
	allow := map[string]struct{}{"a": {}, "b": {}}
	var in []Clip
	for i := 0; i < PerPlayer+2; i++ {
		in = append(in, Clip{ID: fmt.Sprintf("a%d", i), SteamID: "a", URL: "https://media2.allstar.gg/a.mp4"})
	}
	in = append(in,
		Clip{ID: "fora", SteamID: "z", URL: "https://media2.allstar.gg/z.mp4"},
		Clip{ID: "b1", SteamID: "b", URL: "https://media2.allstar.gg/b.mp4"},
		Clip{ID: "dup", SteamID: "b", URL: ""},
		Clip{ID: "b1", SteamID: "b", URL: "https://media2.allstar.gg/b.mp4"},
	)
	got := Select(in, allow)
	if len(got) != PerPlayer+1 {
		t.Fatalf("len = %d, queria %d de a e 1 de b", len(got), PerPlayer)
	}
	if got[0].SteamID != "a" || got[PerPlayer].ID != "b1" {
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
	// Duas páginas da matilha e uma busca para cada um que ficou com menos de PerPlayer.
	if calls != 4 {
		t.Fatalf("buscas = %d, queria 4", calls)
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

func TestBestFillsPlayersMissingFromTheGroupRanking(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables struct {
				IDs []string `json:"ids"`
			} `json:"variables"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		node := func(id, steam string) string {
			return `{"id":"` + id + `","title":"t","views":1,"duration":10,"url":"https://media2.allstar.gg/` + id + `.mp4","thumbnailUrl":"https://media2.allstar.gg/x.jpg","playerGameIdentifier":"` + steam + `","createdAt":"2026-12-07T15:00:00Z"}`
		}
		var nodes []string
		if len(body.Variables.IDs) == 1 && body.Variables.IDs[0] == "76561198000000002" {
			nodes = []string{node("b1", "76561198000000002"), node("b2", "76561198000000002"), node("b3", "76561198000000002")}
		} else {
			for i := 0; i < PerPlayer+1; i++ {
				nodes = append(nodes, node(fmt.Sprintf("a%d", i), "76561198000000001"))
			}
		}
		w.Write([]byte(`{"data":{"clipsNew":{"nodes":[` + strings.Join(nodes, ",") + `],"pageInfo":{"hasNextPage":false}}}}`))
	}))
	defer srv.Close()
	c := NewClient()
	c.Endpoint = srv.URL
	got, err := c.Best(context.Background(), []string{"76561198000000001", "76561198000000002"})
	if err != nil {
		t.Fatal(err)
	}
	n := map[string]int{}
	for _, cl := range got {
		n[cl.SteamID]++
	}
	if n["76561198000000001"] != PerPlayer || n["76561198000000002"] != 3 {
		t.Fatalf("por pessoa: %v", n)
	}
}

func TestFits(t *testing.T) {
	end := time.Date(2026, 12, 10, 1, 2, 0, 0, time.UTC)
	ot := Clip{Title: "AK-47 3K in Overtime", PlayedAt: end.Add(-10 * time.Minute)}
	if Fits(ot, "de_cache", end, 13) || !Fits(ot, "de_mirage", end, 30) || !Fits(ot, "", end, 0) {
		t.Fatal("jogada de prorrogação só cabe em partida com mais de 24 rounds (0 = placar desconhecido)")
	}
	late := Clip{Title: "AK-47 3K", PlayedAt: end.Add(84 * time.Minute)}
	if Fits(late, "de_cache", end, 13) {
		t.Fatal("jogada 84 min depois do fim é de outra partida")
	}
	if !Fits(Clip{Title: "M4A4 4K", PlayedAt: end.Add(54 * time.Minute)}, "de_nuke", end, 20) || !Fits(Clip{Title: "M4A4 4K"}, "de_nuke", end, 20) {
		t.Fatal("atraso normal do Allstar, ou sem hora da jogada, ainda cabe")
	}
}

// Caso real: "Mirage AK-47 1V4 Clutch" estava ligado a uma partida de Ancient.
func TestFitsMapInTitle(t *testing.T) {
	end := time.Date(2026, 12, 10, 1, 2, 0, 0, time.UTC)
	c := Clip{Title: "Mirage AK-47 1V4 Clutch"}
	if Fits(c, "de_ancient", end, 21) || !Fits(c, "de_mirage", end, 21) || !Fits(c, "", end, 21) {
		t.Fatal("título com mapa só cabe no mesmo mapa")
	}
	for title, gm := range map[string]string{"Dust II AWP 4K": "de_dust2", "dust2 deagle 3K": "de_dust2", "AK-47 3K on a Force Buy": "de_inferno", "Cache-Clutch": "de_cache"} {
		if !Fits(Clip{Title: title}, gm, end, 20) {
			t.Errorf("%q devia caber em %s", title, gm)
		}
	}
	if Fits(Clip{Title: "Dust II AWP 4K"}, "de_nuke", end, 20) {
		t.Error("Dust II não cabe em Nuke")
	}
}
