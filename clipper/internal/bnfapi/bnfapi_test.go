package bnfapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestClient(t *testing.T) {
	var gotMeta Meta
	var gotVideo []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":"token inválido"}`))
			return
		}
		switch r.URL.Path {
		case "/api/clipper/players":
			w.Write([]byte(`{"players":[{"steam64":"1","name":"Zuza","auth":"A","known":"K"}],"pack":[{"steam64":"1","name":"Zuza"}]}`))
		case "/api/clipper/advance":
			var in map[string]string
			json.NewDecoder(r.Body).Decode(&in)
			if in["from"] != "K" || in["to"] != "K2" {
				w.WriteHeader(400)
			}
		case "/api/clipper/clips":
			mr, _ := r.MultipartReader()
			p, _ := mr.NextPart()
			json.NewDecoder(p).Decode(&gotMeta)
			p, _ = mr.NextPart()
			gotVideo, _ = io.ReadAll(p)
			w.WriteHeader(201)
			w.Write([]byte(`{"id":"abc","url":"https://x/m/abc.mp4"}`))
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	c := New(srv.URL, "tok")
	ps, err := c.Players(ctx)
	if err != nil || len(ps.Players) != 1 || ps.Players[0].Auth != "A" || len(ps.Pack) != 1 {
		t.Fatalf("players: %+v %v", ps, err)
	}
	if err := c.Advance(ctx, "1", "K", "K2"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "c.mp4")
	os.WriteFile(path, []byte("video"), 0o600)
	id, url, dup, err := c.Upload(ctx, Meta{Key: "m:1:r1:2", Steam64: "1", Title: "Ace"}, path)
	if err != nil || id != "abc" || url == "" || dup || gotMeta.Title != "Ace" || string(gotVideo) != "video" {
		t.Fatalf("upload: %q %q %v %v %+v %q", id, url, dup, err, gotMeta, gotVideo)
	}
	bad := New(srv.URL, "x")
	if _, err := bad.Players(ctx); err == nil || Retry(err) {
		t.Fatalf("401 não é para repetir: %v", err)
	}
}
