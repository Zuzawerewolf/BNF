package cs2dl

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/clipper/internal/console"
)

func TestDecode(t *testing.T) {
	// Códigos de partidas Premier de verdade e o id do resultado que o CS2 pôs no nome da demo
	// (match730_003860042651155824767_….dem).
	cases := []struct {
		code           string
		match, outcome uint64
		token          uint16
	}{
		{"CSGO-MHjd2-YEVuQ-SFpid-bvr5e-CY5dK", 3860038171504935063, 3860042651155824767, 29358},
		{"CSGO-EcWb4-PtGNp-vsWeM-xsEpN-ObCRE", 3860059057930895428, 3860062193257021544, 13693},
	}
	for _, c := range cases {
		m, o, tk, err := Decode(c.code)
		if err != nil || m != c.match || o != c.outcome || tk != c.token {
			t.Errorf("%s: %d %d %d %v", c.code, m, o, tk, err)
		}
	}
	for _, bad := range []string{"", "CSGO-aaaa-aaaaa-aaaaa-aaaaa-aaaaa", "CSGO-aaaaa-aaaaa-aaaaa-aaaaa-aaaa0", "csgo_download_match x; quit"} {
		if _, _, _, err := Decode(bad); err == nil {
			t.Errorf("%q passou", bad)
		}
	}
}

type fakeGame struct{ asked int }

func (g *fakeGame) Ensure(context.Context) (*console.Netcon, error) {
	g.asked++
	return nil, errors.New("sem jogo no teste")
}
func (g *fakeGame) Close(string) {}

// Com o .dem.info de outra vez e sem a demo, baixa direto do servidor de replay, sem pedir ao
// jogo: o nome do .info diz o servidor, o resultado e o token.
func TestGetDirectFromReplayServer(t *testing.T) {
	demo, _ := hex.DecodeString("425a683931415926535973788807000004df804000400010001602480006028c002000221a4683c9342980008a844ef9d92595819f0b9f8bb9229c284839bc440380")
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Path
		if strings.Contains(r.URL.Path, "sumiu") {
			http.NotFound(w, r)
			return
		}
		w.Write(demo)
	}))
	defer srv.Close()
	code := "CSGO-XkTwf-f7Eeq-7AJNP-ThxAP-iwa3K"
	_, outcome, _, err := Decode(code)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	replays := filepath.Join(dir, "replays")
	os.MkdirAll(replays, 0o755)
	info := filepath.Join(replays, fmt.Sprintf("match730_%021d_1316353756_201.dem.info", outcome))
	os.WriteFile(info, []byte("info"), 0o644)
	g := &fakeGame{}
	d := &Downloader{CSGODir: dir, Game: g, ReplayURL: srv.URL + "/%s/%s_%s.dem.bz2"}
	dst := filepath.Join(dir, "out", code+".dem")
	if err := d.Get(context.Background(), code, dst); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("/201/%021d_1316353756.dem.bz2", outcome); got != want {
		t.Fatalf("pediu %s, queria %s", got, want)
	}
	if b, _ := os.ReadFile(dst); string(b) != "PBDEMS2\x00 demo de teste" || g.asked != 0 {
		t.Fatalf("demo %q, pediu ao jogo %d vezes", b, g.asked)
	}
	if _, err := os.Stat(info); !os.IsNotExist(err) {
		t.Fatal("o .info ficou")
	}

	// Servidor sem a demo: cai para o jogo, sem deixar arquivo pela metade.
	d.ReplayURL = srv.URL + "/sumiu/%s/%s_%s.dem.bz2"
	os.WriteFile(info, []byte("info"), 0o644)
	os.Remove(dst)
	if err := d.Get(context.Background(), code, dst); err == nil || g.asked != 1 {
		t.Fatalf("err %v, pediu ao jogo %d vezes", err, g.asked)
	}
	if _, err := os.Stat(dst + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("ficou .tmp")
	}
}
