package web

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

// TestClipperRenders passa por um pedido inteiro: o catálogo chega, alguém pede o bang em
// aliado, o gravador vê o pedido, manda o clipe e a bot recebe quem pediu.
func TestClipperRenders(t *testing.T) {
	s, st, _ := clipperSite(t)
	s.Board = clipper.OpenBoard(t.TempDir())
	const code = "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2"
	bang := code + ":" + fake.ID(1) + ":r3:5000"
	cat := clipper.Catalog{Match: code, Code: code, Map: "de_mirage", Players: 10, Pack: []string{fake.ID(1), "76561198000000999"},
		Moments: []clipper.Moment{
			{Key: bang, Steam64: fake.ID(1), Round: 3, Title: "Mirage Bang em aliado", Kind: clipper.KindFail},
			{Key: code + ":76561198000000999:r4:100", Steam64: "76561198000000999", Title: "De fora"}, // não é da matilha
			{Key: "outra:" + fake.ID(1) + ":r1:1", Steam64: fake.ID(1), Title: "Chave de outra partida"},
		}}
	body, _ := json.Marshal(cat)
	if w := call(s, "POST", "/api/clipper/catalog", testToken, "application/json", body); w.Code != 200 {
		t.Fatalf("catálogo: %d %s", w.Code, w.Body)
	}
	got, ok := s.Board.Catalog(code)
	if !ok || len(got.Moments) != 1 || len(got.Pack) != 1 {
		t.Fatalf("o catálogo devia ficar só com o lance da matilha: %+v", got)
	}
	if _, err := s.Board.AddRender(clipper.Render{Match: code, Key: bang, By: 42, Chat: -100}, now); err != nil {
		t.Fatal(err)
	}
	var players struct {
		Renders []struct{ Key, Code, Match string } `json:"renders"`
	}
	w := call(s, "GET", "/api/clipper/players", testToken, "", nil)
	if json.Unmarshal(w.Body.Bytes(), &players) != nil || len(players.Renders) != 1 || players.Renders[0].Key != bang {
		t.Fatalf("o gravador não viu o pedido: %s", w.Body)
	}
	var mu sync.Mutex
	var delivered []clipper.Render
	var clip subs.Clip
	ch := make(chan struct{}, 1)
	s.OnRender = func(done []clipper.Render, c subs.Clip) {
		mu.Lock()
		delivered, clip = done, c
		mu.Unlock()
		ch <- struct{}{}
	}
	clipped := false
	s.OnClip = func(subs.Clip) { clipped = true }
	ctype, raw := clipBody(t, ClipMeta{Key: bang, Steam64: fake.ID(1), Title: "Mirage Bang em aliado", Map: "de_mirage", Request: true}, mp4Bytes())
	if w := call(s, "POST", "/api/clipper/clips", testToken, ctype, raw); w.Code != 201 {
		t.Fatalf("envio: %d %s", w.Code, w.Body)
	}
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("a bot não ficou sabendo do clipe pronto")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(delivered) != 1 || delivered[0].By != 42 || delivered[0].State != clipper.RenderDone || clip.Key != bang {
		t.Fatalf("entrega: %+v %+v", delivered, clip)
	}
	if clipped {
		t.Error("o lance pedido não é clipe novo: não vai no privado de ninguém nem na Central")
	}
	if c, ok := st.ByKey(bang); !ok || !c.Auto() {
		t.Fatal("o clipe pedido não ficou no site")
	}
	if len(s.Board.Pending()) != 0 {
		t.Fatal("o pedido continuou na fila")
	}
}

func TestClipperRenderFailed(t *testing.T) {
	s, _, _ := clipperSite(t)
	s.Board = clipper.OpenBoard(t.TempDir())
	const code = "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2"
	key := code + ":" + fake.ID(1) + ":r3:5000"
	s.Board.SetCatalog(clipper.Catalog{Match: code, Code: code, Moments: []clipper.Moment{{Key: key, Steam64: fake.ID(1), Title: "Mirage 2K"}}}, now)
	s.Board.AddRender(clipper.Render{Match: code, Key: key, By: 1}, now)
	ch := make(chan []clipper.Render, 1)
	s.OnRender = func(done []clipper.Render, _ subs.Clip) { ch <- done }
	body, _ := json.Marshal(map[string]string{"key": key, "reason": "a Valve já apagou a demo dessa partida"})
	if w := call(s, "POST", "/api/clipper/render-failed", testToken, "application/json", body); w.Code != 200 {
		t.Fatalf("falha: %d %s", w.Code, w.Body)
	}
	select {
	case done := <-ch:
		if len(done) != 1 || done[0].State != clipper.RenderFailed || done[0].Err == "" {
			t.Fatalf("fechou errado: %+v", done)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a bot não ficou sabendo da falha")
	}
}

func TestLancesPage(t *testing.T) {
	s, st, _ := clipperSite(t)
	s.Board = clipper.OpenBoard(t.TempDir())
	const code = "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2"
	ready, wait := code+":"+fake.ID(1)+":r3:100", code+":"+fake.ID(1)+":r5:900"
	s.Board.SetCatalog(clipper.Catalog{Match: code, Code: code, Map: "de_mirage", Players: 4, Pack: []string{fake.ID(1)}, PlayedAt: now,
		Moments: []clipper.Moment{{Key: ready, Steam64: fake.ID(1), Round: 3, Title: "Mirage AK-47 3K", Score: 6},
			{Key: wait, Steam64: fake.ID(1), Round: 5, Title: "Mirage Bang em aliado", Kind: clipper.KindFail, Score: 4}}}, now)
	c, err := st.Add(subs.Clip{Title: "Mirage AK-47 3K", SteamID: fake.ID(1), Source: subs.SourceBNF, Key: ready}, bytes.NewReader(mp4Bytes()), 0, now)
	if err != nil {
		t.Fatal(err)
	}
	s.Board.AddRender(clipper.Render{Match: code, Key: wait, By: 1}, now)
	s.Board.SetStatus(clipper.Status{At: time.Now(), RenderSecs: 180, Job: &clipper.Progress{Key: wait, Stage: "gravando", Pct: 40}})

	w := call(s, "GET", "/lances", "", "", nil)
	page := w.Body.String()
	for _, want := range []string{"Lances das partidas", "Mirage · Parceiros", `href="/clipe/` + c.ID + `"`, "Bang em aliado", "vacilo", `class="lance-bar"`, "AK-47 3K"} {
		if w.Code != 200 || !strings.Contains(page, want) {
			t.Fatalf("faltou %q na página (%d)", want, w.Code)
		}
	}
	var api struct {
		Jobs []struct {
			Key, Stage string
			Pct, Mins  int
		} `json:"jobs"`
	}
	w = call(s, "GET", "/api/lances", "", "", nil)
	if json.Unmarshal(w.Body.Bytes(), &api) != nil || len(api.Jobs) != 1 || api.Jobs[0].Key != wait || api.Jobs[0].Stage != "gravando" || api.Jobs[0].Pct != 40 {
		t.Fatalf("api da barra: %s", w.Body)
	}
}
