package web

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/overwatch"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

func owSite(t *testing.T) (*Site, *subs.Store, *overwatch.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := subs.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := overwatch.Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	s := site(t)
	s.Subs, s.Cases = st, cs
	s.Refresh()
	return s, st, cs
}

func postDemo(s *Site, fields map[string]string, demo []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, k := range []string{"t", "suspeito", "partida", "mapa", "rodadas", "nota"} {
		if v, ok := fields[k]; ok {
			mw.WriteField(k, v)
		}
	}
	if demo != nil {
		fw, _ := mw.CreateFormFile("demo", "partida.dem")
		fw.Write(demo)
	}
	mw.Close()
	r := httptest.NewRequest("POST", "/overwatch/enviar", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

var demoBytes = append([]byte("PBDEMS2\x00"), bytes.Repeat([]byte{3}, 2000)...)

func TestOverwatchFormNeedsItsOwnLink(t *testing.T) {
	s, st, cs := owSite(t)
	clip := st.Sign(42, "@zuza", time.Now().Add(time.Hour))
	if w := get(s, "GET", "/overwatch/enviar?t="+url.QueryEscape(clip)); strings.Contains(w.Body.String(), "<form") {
		t.Fatal("o link do formulário de clipe não pode abrir o do Overwatch")
	}
	if w := postDemo(s, map[string]string{"t": clip, "suspeito": "x"}, demoBytes); w.Code != 403 || len(cs.List()) != 0 {
		t.Fatalf("POST com link de clipe = %d, %d casos", w.Code, len(cs.List()))
	}
	tok := st.SignFor("overwatch", 42, "@zuza", time.Now().Add(time.Hour))
	w := get(s, "GET", "/overwatch/enviar?t="+url.QueryEscape(tok))
	if body := w.Body.String(); !strings.Contains(body, `name="demo"`) || !strings.Contains(body, "@zuza") ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "form-action 'self'") {
		t.Fatal("com o link certo o formulário abre")
	}
}

func TestOverwatchCaseLifecycle(t *testing.T) {
	s, st, cs := owSite(t)
	tok := st.SignFor("overwatch", 42, "@zuza", time.Now().Add(time.Hour))
	match := s.view.Load().Feed[0].MatchID
	w := postDemo(s, map[string]string{"t": tok, "suspeito": "<b>fulano</b>", "partida": "https://leetify.com/app/match-details/" + match + "/overview",
		"mapa": "de_nuke", "rodadas": "7 a 12"}, demoBytes)
	if w.Code != 303 || !strings.HasPrefix(w.Header().Get("Location"), "/overwatch/") {
		t.Fatalf("envio = %d %s", w.Code, w.Body.String())
	}
	c := cs.List()[0]
	path := "/overwatch/" + c.ID
	page := get(s, "GET", path).Body.String()
	for _, want := range []string{"&lt;b&gt;fulano&lt;/b&gt;", `href="/partida/` + match + `"`, "Peça o link da demo no bot", "t.me/BadNewsFursapp?start=overwatch", "Em votação", "7 a 12"} {
		if !strings.Contains(page, want) {
			t.Fatalf("página do caso sem %q", want)
		}
	}
	if !strings.Contains(get(s, "GET", "/overwatch").Body.String(), path) {
		t.Fatal("a lista tem que mostrar o caso")
	}
	if strings.Contains(get(s, "GET", "/sitemap.xml").Body.String(), "/overwatch/") {
		t.Fatal("caso não vai para o sitemap")
	}
	if strings.Contains(page, path+"/demo") {
		t.Fatal("a página pública não tem link direto para a demo")
	}
	d := get(s, "GET", path+"/demo?t="+url.QueryEscape(st.SignFor(overwatch.DemoPass, 7, c.ID, time.Now().Add(time.Hour))))
	if d.Code != 200 || d.Header().Get("Content-Disposition") != `attachment; filename="bnf-overwatch-`+c.ID+`.dem"` ||
		d.Header().Get("Content-Type") != "application/octet-stream" || !bytes.Equal(d.Body.Bytes(), demoBytes) {
		t.Fatalf("download = %d %v", d.Code, d.Header())
	}

	// Passados os 7 dias: fecha, a demo some e a página fica com o resultado.
	cs.Vote(c.ID, 7, overwatch.Cheater, time.Now())
	if n, err := cs.Sweep(time.Now().Add(overwatch.Window)); n != 1 || err != nil {
		t.Fatalf("sweep = %d %v", n, err)
	}
	s.Refresh()
	page = get(s, "GET", path).Body.String()
	if !strings.Contains(page, "Veredito") || !strings.Contains(page, "foi apagada") || strings.Contains(page, path+"/demo") {
		t.Fatal("caso fechado mostra o veredito e não oferece download")
	}
	if get(s, "GET", path+"/demo?t="+url.QueryEscape(st.SignFor(overwatch.DemoPass, 7, c.ID, time.Now().Add(time.Hour)))).Code != 404 {
		t.Fatal("demo apagada dá 404")
	}
}

func TestOverwatchPageHidesTelegramHandle(t *testing.T) {
	s, _, cs := owSite(t)
	named, _ := cs.Add(overwatch.Case{By: 1, ByName: "Lobo", Suspect: "x"}, bytes.NewReader(demoBytes), time.Now())
	handle, _ := cs.Add(overwatch.Case{By: 2, ByName: "@lobo_tg", Suspect: "y"}, bytes.NewReader(demoBytes), time.Now())
	s.Refresh()
	if page := get(s, "GET", "/overwatch/"+named.ID).Body.String(); !strings.Contains(page, "<dd>Lobo</dd>") {
		t.Fatal("quem mandou aparece pelo nome na matilha")
	}
	page := get(s, "GET", "/overwatch/"+handle.ID).Body.String()
	if strings.Contains(page, "lobo_tg") || !strings.Contains(page, "um membro da matilha") {
		t.Fatal("o @ do Telegram não pode aparecer na página pública")
	}
}

func TestOverwatchDemoNeedsPersonalLink(t *testing.T) {
	s, st, cs := owSite(t)
	c, _ := cs.Add(overwatch.Case{By: 1, Suspect: "x"}, bytes.NewReader(demoBytes), time.Now())
	other, _ := cs.Add(overwatch.Case{By: 2, Suspect: "y"}, bytes.NewReader(demoBytes), time.Now())
	path := "/overwatch/" + c.ID + "/demo?t="
	for name, tok := range map[string]string{
		"sem link":      "",
		"vencido":       st.SignFor(overwatch.DemoPass, 7, c.ID, time.Now().Add(-time.Minute)),
		"de outro caso": st.SignFor(overwatch.DemoPass, 7, other.ID, time.Now().Add(time.Hour)),
		"de outro uso":  st.SignFor("overwatch", 7, c.ID, time.Now().Add(time.Hour)),
		"de clipe":      st.Sign(7, c.ID, time.Now().Add(time.Hour)),
	} {
		w := get(s, "GET", path+url.QueryEscape(tok))
		if w.Code != 403 || !strings.Contains(w.Body.String(), "Peça o link da demo no bot") || w.Body.Len() > 1000 {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if w := get(s, "GET", path+url.QueryEscape(st.SignFor(overwatch.DemoPass, 7, c.ID, time.Now().Add(time.Hour)))); w.Code != 200 {
		t.Fatalf("com o link certo baixa: %d", w.Code)
	}
}

func TestOverwatchTokenMustComeFirst(t *testing.T) {
	s, st, cs := owSite(t)
	tok := st.SignFor("overwatch", 42, "Zuza", time.Now().Add(time.Hour))
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("suspeito", "x")
	mw.WriteField("t", tok)
	fw, _ := mw.CreateFormFile("demo", "partida.dem")
	fw.Write(demoBytes)
	mw.Close()
	r := httptest.NewRequest("POST", "/overwatch/enviar", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 403 || len(cs.List()) != 0 {
		t.Fatalf("link fora da primeira parte = %d, %d casos", w.Code, len(cs.List()))
	}
	if w := postDemo(s, map[string]string{"t": tok, "suspeito": "x"}, demoBytes); w.Code != 303 {
		t.Fatalf("com o link primeiro = %d", w.Code)
	}
}

func TestOverwatchReplicaKeepsNothing(t *testing.T) {
	s, st, cs := owSite(t)
	tok := st.SignFor("overwatch", 42, "@zuza", time.Now().Add(time.Hour))
	c, err := cs.Add(overwatch.Case{By: 1, Suspect: "x"}, bytes.NewReader(demoBytes), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	s.ReadOnly = true
	if w := postDemo(s, map[string]string{"t": tok, "suspeito": "y"}, demoBytes); w.Code != 503 || len(cs.List()) != 1 {
		t.Fatalf("envio na réplica = %d, %d casos", w.Code, len(cs.List()))
	}
	if w := get(s, "GET", "/overwatch/"+c.ID+"/demo?t="+url.QueryEscape(st.SignFor(overwatch.DemoPass, 7, c.ID, time.Now().Add(time.Hour)))); w.Code != 503 {
		t.Fatalf("download na réplica = %d", w.Code)
	}
}
