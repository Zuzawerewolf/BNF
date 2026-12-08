package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
)

func proClient(t *testing.T, srv *httptest.Server) *leetify.Client {
	t.Helper()
	c := leetify.NewClient("k")
	c.BaseURL = srv.URL
	c.MinGap = 0
	c.Attempts = 1
	return c
}

func postForm(s http.Handler, path string, form url.Values, ip string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = ip
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestProMatchIsThisMapNotThePack(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if !strings.Contains(r.URL.Path, "/v2/matches/") {
			t.Errorf("consulta errada: %s", r.URL.Path)
		}
		io.WriteString(w, `{
			"id":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
			"map_name":"de_mirage",
			"data_source":"faceit",
			"finished_at":"2026-12-01T18:00:00Z",
			"stats":[{
				"steam64_id":"76561198000000001",
				"name":"<script>alert(1)</script>s1mple",
				"total_kills":22,"total_deaths":14,"rounds_count":24,
				"multi1k":8,"multi2k":4,"multi3k":1,
				"leetify_rating":1.4,
				"accuracy_head":0.28,
				"reaction_time":0.48
			}]
		}`)
	}))
	defer srv.Close()
	s := site(t)
	s.Leetify = proClient(t, srv)
	q := "https://leetify.com/app/match-details/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee/overview"
	w := postForm(s, "/pro", url.Values{"q": {q}}, "203.0.113.9:4000")
	body := w.Body.String()
	if w.Code != 200 || calls.Load() != 1 {
		t.Fatalf("página %d, chamadas %d, corpo %s", w.Code, calls.Load(), body)
	}
	if !strings.Contains(body, "Conta da partida") || !strings.Contains(body, "conta da partida") {
		t.Fatal("não rotulou como conta da partida")
	}
	if !strings.Contains(body, "não entra no ranking da matilha") || !strings.Contains(body, "Não é a Nota do Grupo da pessoa") {
		t.Fatal("faltou deixar claro que não é o ranking")
	}
	if !strings.Contains(body, "não veio") || !strings.Contains(body, "Aim") {
		t.Fatal("tinha que mostrar o componente que a partida não trouxe")
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("nome da partida voltou como HTML cru")
	}
	if !strings.Contains(body, "s1mple") {
		t.Fatal("nome do jogador sumiu")
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self'") {
		t.Fatalf("CSP: %s", csp)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache: %s", cc)
	}
}

func TestProProfileOneFetch(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if !strings.Contains(r.URL.Path, "/v3/profile") {
			t.Errorf("consulta errada: %s", r.URL.Path)
		}
		io.WriteString(w, `{
			"privacy_mode":"public",
			"name":"NiKo",
			"steam64_id":"76561198000000009",
			"total_matches":800,
			"winrate":0.58,
			"ranks":{"premier":25000,"leetify":3.1},
			"rating":{"aim":90,"utility":70,"positioning":66},
			"stats":{"accuracy_head":22,"reaction_time_ms":480}
		}`)
	}))
	defer srv.Close()
	s := site(t)
	s.Leetify = proClient(t, srv)
	w := postForm(s, "/pro", url.Values{"q": {"76561198000000009"}}, "203.0.113.10:4000")
	body := w.Body.String()
	if w.Code != 200 || calls.Load() != 1 {
		t.Fatalf("página %d, chamadas %d", w.Code, calls.Load())
	}
	if !strings.Contains(body, "Fórmula da matilha") || !strings.Contains(body, "fórmula da matilha") || !strings.Contains(body, "Não entra no ranking daqui") {
		t.Fatal("perfil não ficou rotulado")
	}
	if !strings.Contains(body, "HLTV Rating") || !strings.Contains(body, "não veio") {
		t.Fatal("HLTV tinha que aparecer como não veio")
	}
	if strings.Contains(body, ">conta da partida<") {
		t.Fatal("perfil não pode parecer conta de uma partida")
	}
}

func TestProRejectsGarbage(t *testing.T) {
	s := site(t)
	w := postForm(s, "/pro", url.Values{"q": {"oi"}}, "203.0.113.11:1")
	if w.Code != 400 || !strings.Contains(w.Body.String(), "Cola um link") {
		t.Fatalf("lixo = %d", w.Code)
	}
}
