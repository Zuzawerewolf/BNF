package faceit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func server(t *testing.T) *Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer chave" {
			http.Error(w, "x", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/players":
			if r.URL.Query().Get("game_player_id") != "765" || r.URL.Query().Get("game") != "cs2" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=600")
			w.Write([]byte(`{"player_id":"abc","nickname":"Fentski","faceit_url":"https://www.faceit.com/{lang}/players/Fentski","games":{"cs2":{"skill_level":8,"faceit_elo":1715}}}`))
		case "/players/abc/stats/cs2":
			w.Header().Set("Cache-Control", "max-age=300")
			w.Write([]byte(`{"lifetime":{"Matches":"412","Win Rate %":"53","Average K/D Ratio":"1.12","Average Headshots %":"48","Current Win Streak":"2","Recent Results":["1","0","1"]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := NewClient("chave")
	c.BaseURL = srv.URL
	return c
}

func TestBySteam(t *testing.T) {
	c := server(t)
	now := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	p, err := c.BySteam(context.Background(), "765", now)
	if err != nil {
		t.Fatal(err)
	}
	if p.Level != 8 || p.Elo != 1715 || p.Matches != 412 || p.KD != 1.12 || p.HS != 48 || len(p.Recent) != 3 || !p.Recent[0] || p.Recent[1] {
		t.Fatalf("player = %+v", p)
	}
	if p.URL != "https://www.faceit.com/en/players/Fentski" {
		t.Fatalf("url = %s", p.URL)
	}
	if !p.Expires.Equal(now.Add(5*time.Minute)) || !p.Fresh(now.Add(4*time.Minute)) || p.Fresh(now.Add(6*time.Minute)) {
		t.Fatalf("vencimento tem que seguir o menor max-age: %v", p.Expires)
	}
	if _, err := c.BySteam(context.Background(), "999", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("sem conta: %v", err)
	}
}

func TestMaxAge(t *testing.T) {
	h := http.Header{}
	if maxAge(h, time.Hour) != time.Hour {
		t.Fatal("sem cabeçalho vale o padrão")
	}
	h.Set("Cache-Control", "no-store")
	if maxAge(h, time.Hour) != 0 {
		t.Fatal("no-store não guarda")
	}
}
