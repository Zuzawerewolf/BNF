package web

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

const testToken = "0123456789abcdef0123456789abcdef"

func clipperSite(t *testing.T) (*Site, *subs.Store, *clipper.Codes) {
	t.Helper()
	s := site(t)
	st, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	codes, err := clipper.Open(filepath.Join(t.TempDir(), "demos.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.Subs, s.Codes, s.ClipperToken = st, codes, testToken
	return s, st, codes
}

func call(s http.Handler, method, path, token, ctype string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func clipBody(t *testing.T, meta any, video []byte) (string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mf, _ := mw.CreateFormField("meta")
	json.NewEncoder(mf).Encode(meta)
	if video != nil {
		vf, _ := mw.CreateFormFile("video", "clip.mp4")
		vf.Write(video)
	}
	mw.Close()
	return mw.FormDataContentType(), buf.Bytes()
}

func mp4Bytes() []byte {
	return append(append([]byte{0, 0, 0, 0x18}, []byte("ftypisom")...), bytes.Repeat([]byte{2}, 300)...)
}

func TestClipperAPI(t *testing.T) {
	s, st, codes := clipperSite(t)
	if err := codes.Set(fake.ID(1), "ABCD-EFGH2-JKLM", "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2", 7, now); err != nil {
		t.Fatal(err)
	}
	// Código de quem saiu da matilha não vai para o gravador.
	codes.Set("76561198999999999", "ABCD-EFGH2-JKLM", "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2", 8, now)

	if w := call(s, "GET", "/api/clipper/players", "", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("sem token: %d", w.Code)
	}
	if w := call(s, "GET", "/api/clipper/players", strings.Repeat("x", 32), "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("token errado: %d", w.Code)
	}
	w := call(s, "GET", "/api/clipper/players", testToken, "", nil)
	var got struct {
		Players []clipperPlayer `json:"players"`
		Pack    []clipperPlayer `json:"pack"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("players: %d %s", w.Code, w.Body)
	}
	if len(got.Players) != 1 || got.Players[0].Steam64 != fake.ID(1) || got.Players[0].Auth != "ABCD-EFGH2-JKLM" || got.Players[0].Name == "" {
		t.Fatalf("players: %+v", got.Players)
	}
	if len(got.Pack) < 5 || got.Pack[0].Auth != "" {
		t.Fatalf("pack: %+v", got.Pack)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("a resposta com código não pode ir para cache")
	}

	adv, _ := json.Marshal(map[string]string{"steam64": fake.ID(1), "from": "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2", "to": "CSGO-ABCDE-FGHJK-LMNOP-QRSTU-VWXYZ"})
	if w := call(s, "POST", "/api/clipper/advance", testToken, "application/json", adv); w.Code != 200 || !strings.Contains(w.Body.String(), "true") {
		t.Fatalf("advance: %d %s", w.Code, w.Body)
	}
	if c, _ := codes.Get(fake.ID(1)); c.Known != "CSGO-ABCDE-FGHJK-LMNOP-QRSTU-VWXYZ" {
		t.Fatalf("known: %+v", c)
	}

	meta := ClipMeta{Key: "match1:" + fake.ID(2) + ":r4-6", Steam64: fake.ID(2), Title: "Mirage 4K AK-47", Map: "de_mirage", PlayedAt: time.Now().Add(-time.Hour)}
	ct, body := clipBody(t, meta, mp4Bytes())
	w = call(s, "POST", "/api/clipper/clips", testToken, ct, body)
	if w.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	list := st.List()
	if len(list) != 1 || !list[0].Auto() || list[0].SteamID != fake.ID(2) || list[0].Map != "de_mirage" || list[0].Key != meta.Key {
		t.Fatalf("guardado: %+v", list)
	}
	ct, body = clipBody(t, meta, mp4Bytes())
	if w := call(s, "POST", "/api/clipper/clips", testToken, ct, body); w.Code != 200 || !strings.Contains(w.Body.String(), "duplicate") || len(st.List()) != 1 {
		t.Fatalf("repetido: %d %s", w.Code, w.Body)
	}

	for name, m := range map[string]ClipMeta{
		"fora da matilha": {Key: "match1:x:r1-1", Steam64: "76561198999999999", Title: "x"},
		"key ruim":        {Key: "a b", Steam64: fake.ID(2), Title: "x"},
		"mapa ruim":       {Key: "match1:y:r1-1", Steam64: fake.ID(2), Title: "x", Map: "<script>"},
	} {
		ct, body := clipBody(t, m, mp4Bytes())
		if w := call(s, "POST", "/api/clipper/clips", testToken, ct, body); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	ct, body = clipBody(t, ClipMeta{Key: "match1:z:r1-1", Steam64: fake.ID(2), Title: "x"}, []byte("não é vídeo"))
	if w := call(s, "POST", "/api/clipper/clips", testToken, ct, body); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("não vídeo: %d", w.Code)
	}

	s.ReadOnly = true
	if w := call(s, "POST", "/api/clipper/advance", testToken, "application/json", adv); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("réplica: %d", w.Code)
	}
	s.ClipperToken = "curto"
	if w := call(s, "GET", "/api/clipper/players", "curto", "", nil); w.Code != http.StatusNotFound {
		t.Fatalf("token curto liga a API: %d", w.Code)
	}
}

func TestClipperStatusAndRequests(t *testing.T) {
	s, _, _ := clipperSite(t)
	s.Board = clipper.OpenBoard(t.TempDir())
	const code = "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2"
	if _, err := s.Board.Request(fake.ID(2), code, now); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Requests []clipper.Request `json:"requests"`
	}
	w := call(s, "GET", "/api/clipper/players", testToken, "", nil)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Requests) != 1 || got.Requests[0].Code != code {
		t.Fatalf("pedidos: %d %s", w.Code, w.Body)
	}
	body, _ := json.Marshal(clipper.Status{AvgSecs: 240, Queue: []clipper.QueueJob{{Code: code, Steam64: fake.ID(2)}}})
	if w := call(s, "POST", "/api/clipper/status", testToken, "application/json", body); w.Code != 200 {
		t.Fatalf("status: %d %s", w.Code, w.Body)
	}
	if st, ok := s.Board.Status(); !ok || st.At.IsZero() || len(st.Queue) != 1 || len(s.Board.Requests()) != 0 {
		t.Fatalf("quadro: %+v %v %+v", st, ok, s.Board.Requests())
	}
	if w := call(s, "POST", "/api/clipper/status", "token-errado-token-errado-token-errado", "application/json", body); w.Code != 401 {
		t.Fatalf("sem token: %d", w.Code)
	}
}

func TestClipperReplace(t *testing.T) {
	s, st, _ := clipperSite(t)
	meta := ClipMeta{Key: "match1:" + fake.ID(2) + ":r4-6", Steam64: fake.ID(2), Title: "Mirage 4K AK-47", Map: "de_mirage"}
	ct, body := clipBody(t, meta, mp4Bytes())
	if w := call(s, "POST", "/api/clipper/clips", testToken, ct, body); w.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	first := st.List()[0]
	sent := 0
	s.OnClip = func(subs.Clip) { sent++ }
	meta.Replace = true
	ct, body = clipBody(t, meta, append(mp4Bytes(), 9))
	if w := call(s, "POST", "/api/clipper/clips", testToken, ct, body); w.Code != http.StatusCreated {
		t.Fatalf("substituir: %d %s", w.Code, w.Body)
	}
	list := st.List()
	if len(list) != 1 || list[0].ID == first.ID || list[0].Key != meta.Key || !list[0].CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("depois de substituir: %+v (antes %+v)", list, first)
	}
	time.Sleep(20 * time.Millisecond)
	if sent != 0 {
		t.Fatal("substituir não avisa de novo no privado")
	}

	// Com post, o regravado vai para a Central.
	posted := make(chan subs.Clip, 1)
	s.OnPost = func(c subs.Clip) { posted <- c }
	meta.Post = true
	ct, body = clipBody(t, meta, append(mp4Bytes(), 8))
	if w := call(s, "POST", "/api/clipper/clips", testToken, ct, body); w.Code != http.StatusCreated {
		t.Fatalf("substituir e postar: %d %s", w.Code, w.Body)
	}
	select {
	case c := <-posted:
		if c.Key != meta.Key || c.ID != st.List()[0].ID {
			t.Fatalf("postou %+v", c)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("não postou")
	}
}
