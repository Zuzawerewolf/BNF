package leetify

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func client(url string) *Client {
	c := NewClient("k")
	c.BaseURL, c.MinGap = url, 0
	return c
}

func TestStatusHandling(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("_leetify_key") != "k" {
			t.Error("chave não foi no header _leetify_key")
		}
		switch r.URL.Query().Get("steam64_id") {
		case "404":
			w.WriteHeader(404)
		case "401":
			w.WriteHeader(401)
		case "json":
			w.Write([]byte(`{"privacy_mode":`))
		case "count":
			w.Header().Set("Date", "Mon, 07 Dec 2026 10:00:00 GMT")
			w.Write([]byte(`{"privacy_mode":"public","total_matches":12.0,"ranks":{"premier":null}}`))
		}
	}))
	defer srv.Close()
	c := client(srv.URL)
	ctx := context.Background()

	if _, _, err := c.Profile(ctx, "404"); !errors.Is(err, ErrNotFound) {
		t.Errorf("404: %v", err)
	}
	calls.Store(0)
	var he *HTTPError
	if _, _, err := c.Profile(ctx, "401"); !errors.As(err, &he) || he.Code != 401 || calls.Load() != 1 {
		t.Errorf("401 não pode ter retry: err=%v chamadas=%d", err, calls.Load())
	}
	if _, _, err := c.Profile(ctx, "json"); err == nil {
		t.Error("JSON quebrado tem que virar erro, nunca dado")
	}
	p, at, err := c.Profile(ctx, "count")
	if err != nil || p.TotalMatches != 12 || p.Ranks.Premier != nil {
		t.Errorf("contagem 12.0 e null: %+v %v", p, err)
	}
	if !at.Equal(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("data da busca vem do header Date: %v", at)
	}
}

func TestRetryAfterAnd5xx(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(502)
			return
		}
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	ms, _, err := client(srv.URL).Matches(context.Background(), "x")
	if err != nil || ms == nil || calls.Load() != 2 {
		t.Errorf("502 devia tentar de novo: err=%v chamadas=%d", err, calls.Load())
	}
}

func TestConcurrencyLimit(t *testing.T) {
	var cur, peak atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := cur.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		cur.Add(-1)
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := client(srv.URL)
	done := make(chan struct{})
	for range 10 {
		go func() { c.Profile(context.Background(), "x"); done <- struct{}{} }()
	}
	for range 10 {
		<-done
	}
	if peak.Load() > 2 {
		t.Errorf("no máximo 2 chamadas ao mesmo tempo no Leetify; pico %d", peak.Load())
	}
}

func TestContextCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, _, err := client(srv.URL).Profile(ctx, "x"); err == nil {
		t.Error("503 sem fim devia dar erro")
	}
	if time.Since(start) > time.Second {
		t.Error("cancelamento não interrompeu a espera entre tentativas")
	}
}
