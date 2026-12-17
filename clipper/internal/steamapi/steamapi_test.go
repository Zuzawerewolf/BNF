package steamapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if !strings.HasSuffix(r.URL.Path, "/ICSGOPlayers_730/GetNextMatchSharingCode/v1/") || q.Get("key") != "chave-da-steam" {
			http.Error(w, "x", 400)
			return
		}
		switch q.Get("steamidkey") {
		case "BAD":
			w.WriteHeader(403)
			return
		}
		switch q.Get("knowncode") {
		case "old":
			w.WriteHeader(412)
		case "last":
			w.WriteHeader(202)
			w.Write([]byte(`{"result":{"nextcode":"n/a"}}`))
		default:
			w.Write([]byte(`{"result":{"nextcode":"CSGO-next"}}`))
		}
	}))
	defer srv.Close()
	c := New("chave-da-steam")
	c.BaseURL = srv.URL
	ctx := context.Background()
	if got, err := c.Next(ctx, "7656", "AUTH", "CSGO-prev"); err != nil || got != "CSGO-next" {
		t.Fatalf("next: %q %v", got, err)
	}
	if _, err := c.Next(ctx, "7656", "AUTH", "last"); !errors.Is(err, ErrNoNew) {
		t.Fatalf("sem nova: %v", err)
	}
	if _, err := c.Next(ctx, "7656", "BAD", "x"); !errors.Is(err, ErrAuth) {
		t.Fatalf("auth: %v", err)
	}
	if _, err := c.Next(ctx, "7656", "AUTH", "old"); !errors.Is(err, ErrKnown) {
		t.Fatalf("known: %v", err)
	}
	c.BaseURL = "http://127.0.0.1:1"
	if _, err := c.Next(ctx, "7656", "SEGREDO", "x"); err == nil || strings.Contains(err.Error(), "SEGREDO") || strings.Contains(err.Error(), "chave-da-steam") {
		t.Fatalf("o erro não pode levar o código: %v", err)
	}
}
