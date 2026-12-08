package web

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/suggest"
)

func ideaSite(t *testing.T) (*Site, string) {
	t.Helper()
	s := site(t)
	path := filepath.Join(t.TempDir(), "sugestoes.jsonl")
	box, err := suggest.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Ideas = box
	return s, path
}

func TestSuggestionAcceptedAndNotEchoed(t *testing.T) {
	s, path := ideaSite(t)
	home := get(s, "GET", "/")
	if home.Code != 200 || !strings.Contains(home.Body.String(), `name="ideia"`) {
		t.Fatal("a home não mostrou a caixa")
	}
	if csp := home.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self'") {
		t.Fatalf("CSP da home: %s", csp)
	}
	raw := "<script>alert(1)</script><b>um rank de clutch</b>"
	w := postForm(s, "/sugestao", url.Values{"ideia": {raw}}, "198.51.100.4:9")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/sugestao?ok=1" {
		t.Fatalf("aceite = %d %s", w.Code, w.Header().Get("Location"))
	}
	page := get(s, "GET", "/sugestao?ok=1")
	body := page.Body.String()
	if !strings.Contains(body, "Tá com o Zuza") || strings.Contains(body, "<script>") || strings.Contains(body, "um rank de clutch") || strings.Contains(body, "Não preencher") || strings.Contains(home.Body.String(), "Não preencher") {
		t.Fatal("a página devolveu a sugestão, ou em HTML cru")
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "<script>") || strings.Contains(string(saved), "<b>") || !strings.Contains(string(saved), "um rank de clutch") {
		t.Fatalf("arquivo: %s", saved)
	}
	if strings.Contains(get(s, "GET", "/").Body.String(), "um rank de clutch") {
		t.Fatal("a home publicou a sugestão")
	}
}

func TestSuggestionRejectsEmptyAndHuge(t *testing.T) {
	s, path := ideaSite(t)
	if w := postForm(s, "/sugestao", url.Values{"ideia": {"   "}}, "198.51.100.5:9"); w.Code != 303 || w.Header().Get("Location") != "/sugestao?e=vazia" {
		t.Fatalf("vazia = %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := postForm(s, "/sugestao", url.Values{"ideia": {"<i></i>"}}, "198.51.100.5:9"); w.Header().Get("Location") != "/sugestao?e=vazia" {
		t.Fatalf("só tag = %s", w.Header().Get("Location"))
	}
	huge := strings.Repeat("á", suggest.MaxRunes+1)
	if w := postForm(s, "/sugestao", url.Values{"ideia": {huge}}, "198.51.100.6:9"); w.Header().Get("Location") != "/sugestao?e=grande" {
		t.Fatalf("grande = %s", w.Header().Get("Location"))
	}
	if raw, _ := os.ReadFile(path); len(raw) != 0 {
		t.Fatalf("recusa gravou: %s", raw)
	}
	if !strings.Contains(get(s, "GET", "/sugestao?e=vazia").Body.String(), "Faltou a ideia") {
		t.Fatal("erro vazio não apareceu")
	}
}

func TestSuggestionRateAndHoneypot(t *testing.T) {
	s, path := ideaSite(t)
	ip := "198.51.100.7:9"
	for i := 0; i < 5; i++ {
		w := postForm(s, "/sugestao", url.Values{"ideia": {"ideia " + strings.Repeat("x", i+1)}}, ip)
		if w.Header().Get("Location") != "/sugestao?ok=1" {
			t.Fatalf("envio %d = %s", i, w.Header().Get("Location"))
		}
	}
	if w := postForm(s, "/sugestao", url.Values{"ideia": {"mais uma"}}, ip); w.Header().Get("Location") != "/sugestao?e=calma" {
		t.Fatalf("limite = %s", w.Header().Get("Location"))
	}
	before, _ := os.ReadFile(path)
	if w := postForm(s, "/sugestao", url.Values{"ideia": {"bot"}, "site": {"http://spam"}}, "198.51.100.8:9"); w.Header().Get("Location") != "/sugestao?ok=1" {
		t.Fatalf("honeypot = %s", w.Header().Get("Location"))
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) || strings.Contains(string(after), "bot") {
		t.Fatal("honeypot gravou")
	}
}
