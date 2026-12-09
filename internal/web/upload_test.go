package web

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
	"github.com/Zuzawerewolf/BNF/internal/views"
)

func uploadSite(t *testing.T) (*Site, *subs.Store) {
	t.Helper()
	st, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := site(t)
	s.Subs = st
	s.Refresh()
	return s, st
}

func post(s http.Handler, fields map[string]string, video []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, k := range []string{"t", "quem", "titulo", "link"} {
		if v, ok := fields[k]; ok {
			mw.WriteField(k, v)
		}
	}
	if video != nil {
		fw, _ := mw.CreateFormFile("video", "clipe.mp4")
		fw.Write(video)
	}
	mw.Close()
	r := httptest.NewRequest("POST", "/enviar", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func mp4() []byte {
	return append(append([]byte{0, 0, 0, 0x18}, []byte("ftypisom")...), bytes.Repeat([]byte{7}, 4000)...)
}

func TestUploadForm(t *testing.T) {
	s, st := uploadSite(t)
	tok := st.Sign(42, "@zuza", time.Now().Add(time.Hour))

	w := get(s, "GET", "/enviar")
	if w.Code != 200 || strings.Contains(w.Body.String(), "<form") || !strings.Contains(w.Body.String(), "t.me/BadNewsFursapp?start=enviar") {
		t.Fatalf("sem passe o formulário não abre e manda pra bot: %d", w.Code)
	}
	w = get(s, "GET", "/enviar?t="+url.QueryEscape(tok))
	body := w.Body.String()
	if !strings.Contains(body, `enctype="multipart/form-data"`) || !strings.Contains(body, "@zuza") || !strings.Contains(body, fake.ID(1)) {
		t.Fatal("com passe tinha que mostrar o formulário com a matilha")
	}
	if c := w.Header().Get("Content-Security-Policy"); !strings.Contains(c, "form-action 'self'") {
		t.Fatalf("CSP do formulário: %s", c)
	}
	if c := get(s, "GET", "/clips").Header().Get("Content-Security-Policy"); !strings.Contains(c, "form-action 'none'") || !strings.Contains(c, "media-src 'self'") {
		t.Fatalf("CSP das outras páginas: %s", c)
	}
	if w := get(s, "GET", "/enviar?t=lixo"); !strings.Contains(w.Body.String(), "venceu") {
		t.Fatal("passe ruim tinha que avisar")
	}

	// Sem passe válido, nada entra.
	if w := post(s, map[string]string{"t": "lixo", "link": "https://youtu.be/abcdefgh"}, nil); w.Code != 403 || len(st.List()) != 0 {
		t.Fatalf("POST sem passe = %d, %d clipes", w.Code, len(st.List()))
	}
	if w := post(s, map[string]string{"t": "lixo"}, mp4()); w.Code != 403 || len(st.List()) != 0 {
		t.Fatalf("vídeo sem passe = %d, %d clipes", w.Code, len(st.List()))
	}

	w = post(s, map[string]string{"t": tok, "quem": fake.ID(2), "titulo": "Ace de deagle"}, mp4())
	if w.Code != 303 || !strings.HasPrefix(w.Header().Get("Location"), "/clips#m-") {
		t.Fatalf("envio do vídeo = %d %s %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	list := st.List()
	if len(list) != 1 || list[0].SteamID != fake.ID(2) || list[0].By != 42 || list[0].Title != "Ace de deagle" {
		t.Fatalf("clipe guardado: %+v", list)
	}
	c := list[0]
	page := get(s, "GET", "/clips").Body.String()
	if !strings.Contains(page, `id="m-`+c.ID+`"`) || !strings.Contains(page, `src="/m/`+c.File+`"`) || !strings.Contains(page, ">da galera<") {
		i := strings.Index(page, "m-"+c.ID)
		t.Fatalf("o clipe mandado não apareceu na página na hora: %v %v %v", i, strings.Contains(page, `src="/m/`+c.File+`"`), strings.Contains(page, ">da galera<"))
	}
	if !strings.Contains(get(s, "GET", "/player/"+fake.ID(2)).Body.String(), `id="m-`+c.ID+`"`) {
		t.Fatal("o clipe mandado não apareceu no perfil de quem fez a jogada")
	}
	v := get(s, "GET", "/m/"+c.File, "Range", "bytes=0-11")
	if v.Code != 206 || v.Header().Get("Content-Type") != "video/mp4" || v.Body.Len() != 12 {
		t.Fatalf("vídeo com Range = %d %s %d", v.Code, v.Header().Get("Content-Type"), v.Body.Len())
	}
	if get(s, "GET", "/m/../subs.key").Code != 404 || get(s, "GET", "/m/aaaaaaaaaa.mp4").Code != 404 {
		t.Fatal("/m/ entregou o que não devia")
	}

	w = post(s, map[string]string{"t": tok, "link": "https://youtu.be/abcDEF12345", "titulo": "Clutch 1v3"}, nil)
	if w.Code != 303 {
		t.Fatalf("envio de link = %d", w.Code)
	}
	if page := get(s, "GET", "/clips").Body.String(); !strings.Contains(page, "https://i.ytimg.com/vi/abcDEF12345/hqdefault.jpg") || !strings.Contains(page, "Abrir no YouTube") {
		t.Fatal("o link do YouTube não virou card com capa")
	}
	if w := post(s, map[string]string{"t": tok, "link": "https://evil.example/x"}, nil); w.Code != 400 || !strings.Contains(w.Body.String(), "não é aceito") {
		t.Fatalf("link de fora = %d", w.Code)
	}
	if w := post(s, map[string]string{"t": tok}, []byte("não sou vídeo, juro")); w.Code != 400 || !strings.Contains(w.Body.String(), "não parece vídeo") {
		t.Fatalf("arquivo que não é vídeo = %d", w.Code)
	}
}

// Com o envio ligado, só o POST de /enviar entra; o resto do site continua só leitura.
func TestOnlyEnviarAcceptsPost(t *testing.T) {
	s, st := uploadSite(t)
	for _, p := range []string{"/", "/clips", "/mix", "/nota", "/player/" + fake.ID(1)} {
		if w := get(s, "POST", p); w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("POST %s = %d (Allow %q), queria 405", p, w.Code, w.Header().Get("Allow"))
		}
	}
	if w := get(s, "POST", "/m/aaaaaaaaaa.mp4"); w.Code != 404 {
		t.Errorf("POST no vídeo = %d, queria 404", w.Code)
	}
	for _, m := range []string{"PUT", "DELETE", "PATCH"} {
		if w := get(s, m, "/enviar"); w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD, POST" {
			t.Errorf("%s /enviar = %d (Allow %q), queria 405", m, w.Code, w.Header().Get("Allow"))
		}
	}
	if w := post(s, map[string]string{"t": "lixo", "link": "https://youtu.be/abcdefgh"}, nil); w.Code != 403 {
		t.Errorf("POST /enviar sem passe = %d, queria 403", w.Code)
	}
	if n := len(st.List()); n != 0 {
		t.Errorf("entraram %d clipes sem passe", n)
	}
	// A página do formulário também só carrega o clip.js, sem script inline.
	tok := st.Sign(42, "@zuza", time.Now().Add(time.Hour))
	body := get(s, "GET", "/enviar?t="+url.QueryEscape(tok)).Body.String()
	if strings.Count(body, "<script") != 1 || !strings.Contains(body, `src="/s/clip.`) || hasInlineScript(body) {
		t.Error("o formulário deveria ter só o clip.js externo")
	}
}

func TestLatestClipsAreInTheGrid(t *testing.T) {
	s := site(t)
	snap := fake.New(now).Snapshot(now)
	best := allstar.Clip{ID: "best1", Title: "4K", SteamID: fake.ID(1), URL: "https://media2.allstar.gg/b.mp4", CreatedAt: now}
	fresh := allstar.Clip{ID: "novo1", Title: "Ace novo", SteamID: fake.ID(1), URL: "https://media2.allstar.gg/n.mp4", CreatedAt: now}
	snap.Clips = []allstar.Clip{best}
	snap.Week = &allstar.Week{Clip: best, Latest: []allstar.Clip{fresh, best}}
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/clips").Body.String()
	if !strings.Contains(body, `href="#c-novo1"`) || !strings.Contains(body, `id="c-novo1"`) {
		t.Fatal("o clip da lista de últimos tem que estar na grade, senão o link não leva a lugar nenhum")
	}
	if strings.Count(body, ` id="c-best1"`) != 1 {
		t.Fatal("clip repetido na grade")
	}
}

func TestReadOnlyReplicaKeepsNothing(t *testing.T) {
	s, st := uploadSite(t)
	s.ReadOnly = true
	tok := st.Sign(42, "@zuza", time.Now().Add(time.Hour))
	w := post(s, map[string]string{"t": tok, "titulo": "ace"}, mp4())
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "pausado") || !strings.Contains(body, `name="t"`) {
		t.Fatalf("a réplica devia devolver o formulário com o aviso:\n%s", body)
	}
	if n := len(st.List()); n != 0 {
		t.Fatalf("a réplica guardou %d clipes", n)
	}
}

func TestSiteViews(t *testing.T) {
	s := site(t)
	vs, err := views.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Views = vs
	snap := fake.New(now).Snapshot(now)
	snap.Clips = []allstar.Clip{{ID: "ok", Title: "Ace", SteamID: fake.ID(1), URL: "https://media2.allstar.gg/a.mp4", CreatedAt: now, Views: 7}}
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	if body := get(s, "GET", "/clips").Body.String(); !strings.Contains(body, "0 views no site") || !strings.Contains(body, `data-ckey="c-ok"`) {
		t.Fatal("o card tinha que mostrar o contador do site")
	}
	// Chega pelo proxy (renamon, na VPN), que manda o IP real em X-Real-IP. O CF-Connecting-IP
	// vem do cliente quando ele fala direto com o proxy, então trocá-lo não pode contar de novo.
	spoof := 0
	hit := func(path, ip string) int {
		r := httptest.NewRequest("POST", path, nil)
		r.RemoteAddr = "100.105.205.121:40000"
		r.Header.Set("X-Real-IP", ip)
		spoof++
		r.Header.Set("CF-Connecting-IP", fmt.Sprintf("9.9.9.%d", spoof))
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("8.8.8.%d", spoof))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code
	}
	if hit("/v/c-ok", "1.1.1.1") != 204 || hit("/v/c-ok", "1.1.1.1") != 204 || hit("/v/c-ok", "2.2.2.2") != 204 {
		t.Fatal("view de clip que existe tinha que voltar 204")
	}
	if hit("/v/c-naoexiste", "1.1.1.1") != 404 || get(s, "GET", "/v/c-ok").Code != 405 {
		t.Fatal("clip que não existe ou GET não contam")
	}
	if vs.Count("c-ok") != 2 {
		t.Fatalf("views = %d, queria 2 (o mesmo endereço conta uma vez)", vs.Count("c-ok"))
	}
	s.Refresh()
	body := get(s, "GET", "/clips").Body.String()
	if !strings.Contains(body, "2 views no site") || !strings.Contains(body, `data-views="9"`) {
		t.Fatal("a página refeita tinha que mostrar as views novas e somar com as do Allstar na ordem")
	}
	if c := get(s, "GET", "/clips").Header().Get("Content-Security-Policy"); !strings.Contains(c, "connect-src 'self'") {
		t.Fatalf("CSP sem connect-src: %s", c)
	}
}
