package web

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

func TestTrailingSlashNeverLeavesTheSite(t *testing.T) {
	s := site(t)
	for _, p := range []string{"//evil.example/", "///evil.example/", "/\\evil.example/", "//"} {
		w := get(s, http.MethodGet, p)
		if loc := w.Header().Get("Location"); loc != "" {
			t.Errorf("%q redirecionou para %q", p, loc)
		}
	}
	w := get(s, http.MethodGet, "/ranks/")
	if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/ranks" {
		t.Fatalf("/ranks/ deveria ir para /ranks: %d %q", w.Code, w.Header().Get("Location"))
	}
}

func TestAcceptsGzipQuality(t *testing.T) {
	cases := map[string]bool{
		"":                      false,
		"gzip":                  true,
		"br, gzip":              true,
		"gzip;q=0":              false,
		"gzip; q=0.0":           false,
		"gzip;q=0.000":          false,
		"gzip;q=0.5":            true,
		"gzip;q=1":              true,
		"deflate, gzip;q=0.001": true,
		"identity":              false,
	}
	for h, want := range cases {
		if got := acceptsGzip(h); got != want {
			t.Errorf("acceptsGzip(%q) = %v, quero %v", h, got, want)
		}
	}
}

func TestClientIPTrustsOnlyTheProxy(t *testing.T) {
	req := func(remote, real string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = remote
		if real != "" {
			r.Header.Set("X-Real-IP", real)
		}
		return r
	}
	cases := []struct{ remote, real, want string }{
		{"100.105.205.121:5000", "203.0.113.7", "203.0.113.7"},
		{"172.19.0.1:5000", "2001:db8::1", "2001:db8::1"},
		{"127.0.0.1:5000", "198.51.100.2", "198.51.100.2"},
		{"203.0.113.9:5000", "198.51.100.2", "203.0.113.9"},
		{"100.105.205.121:5000", "lixo", "100.105.205.121"},
		{"100.105.205.121:5000", "", "100.105.205.121"},
	}
	for _, c := range cases {
		if got := clientIP(req(c.remote, c.real)); got != c.want {
			t.Errorf("clientIP(%s, %q) = %s, quero %s", c.remote, c.real, got, c.want)
		}
	}
}

// Uma página que não mudou fica com o mesmo asset (e o mesmo gzip); a que mudou ganha um novo.
func TestUpdateReusesUnchangedPages(t *testing.T) {
	s := site(t)
	before := *s.pages.Load()
	if err := s.Update(stats.Build(fake.New(now).Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	after := *s.pages.Load()
	if len(after) != len(before) {
		t.Fatalf("número de páginas mudou: %d → %d", len(before), len(after))
	}
	for p, a := range before {
		if after[p] != a {
			t.Errorf("%s foi refeita sem mudar", p)
		}
	}
	later := now.Add(400 * 24 * time.Hour)
	if err := s.Update(stats.Build(fake.New(later).Snapshot(later), later), later); err != nil {
		t.Fatal(err)
	}
	changed := 0
	for p, a := range *s.pages.Load() {
		if before[p] != a {
			changed++
		}
	}
	if changed == 0 {
		t.Fatal("com dados novos alguma página tinha de mudar")
	}
	if a := (*s.pages.Load())["/404"]; a == nil || a.status != 404 || a.cache != "public, max-age=60" {
		t.Fatalf("/404 errada: %+v", a)
	}
}

func TestSitemap(t *testing.T) {
	s := site(t)
	w := get(s, http.MethodGet, "/sitemap.xml")
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "<loc>https://exemplo.test/ranks</loc>") || !strings.Contains(body, "/player/") {
		t.Fatalf("sitemap: %d\n%s", w.Code, body)
	}
	if strings.Contains(body, "/404") || strings.Contains(body, "/partida/") {
		t.Fatal("sitemap com página que não devia")
	}
	if !strings.Contains(get(s, http.MethodGet, "/robots.txt").Body.String(), "Sitemap: https://exemplo.test/sitemap.xml") {
		t.Fatal("robots.txt sem o sitemap")
	}
}

// Com os mesmos dados, toda página sai igual: senão o ETag muda à toa e o gzip refaz a página.
func TestPagesAreDeterministic(t *testing.T) {
	ref := *site(t).pages.Load()
	for range 5 {
		s := site(t)
		for p, a := range *s.pages.Load() {
			if r := ref[p]; r == nil || r.sum != a.sum {
				t.Errorf("%s mudou com os mesmos dados", p)
			}
		}
	}
}

// HTML em cache de antes do deploy pede o CSS e o JS pelo hash antigo: recebe a versão atual,
// com cache curto, em vez de 404.
func TestOldAssetHashServesCurrentVersion(t *testing.T) {
	s := site(t)
	for _, cur := range []string{s.cssPath, s.jsPath, s.chartJS} {
		stale := cur[:strings.LastIndexByte(cur, '.')-12] + "000000000000" + cur[strings.LastIndexByte(cur, '.'):]
		w := get(s, http.MethodGet, stale)
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatalf("%s (hash velho de %s): %d", stale, cur, w.Code)
		}
		if cc := w.Header().Get("Cache-Control"); cc != movedCache {
			t.Fatalf("%s com cache %q", stale, cc)
		}
		if ct, want := w.Header().Get("Content-Type"), get(s, http.MethodGet, cur).Header().Get("Content-Type"); ct != want {
			t.Fatalf("%s com tipo %q, quero %q", stale, ct, want)
		}
		if cc := get(s, http.MethodGet, cur).Header().Get("Cache-Control"); cc != hashedCache {
			t.Fatalf("o asset atual perdeu o cache longo: %q", cc)
		}
	}
	for _, p := range []string{"/s/naoexiste.000000000000.js", "/s/app.css", "/s/app.zzzzzzzzzzzz.css", "/s/../app.000000000000.css"} {
		if w := get(s, http.MethodGet, p); w.Code == 200 && w.Header().Get("Cache-Control") == movedCache {
			t.Errorf("%s não devia achar asset", p)
		}
	}
}

// Todo link interno de toda página leva a uma página que existe, inclusive os das partidas
// marcadas como "tinha cheater", que saem do feed mas continuam na ficha de quem jogou.
func TestEveryInternalLinkResolves(t *testing.T) {
	s, v := siteWith(t, true, map[string]store.Mark{"duo-0": {By: "Alfa"}, "duo-1": {By: "Alfa"}})
	if len(v.ByID[fake.ID(1)].Excluded) == 0 {
		t.Fatal("o teste precisa de partida marcada")
	}
	href := regexp.MustCompile(`href="(/[^"#?]*)`)
	pages := *s.pages.Load()
	checked := 0
	for p, a := range pages {
		if !strings.HasPrefix(a.ctype, "text/html") {
			continue
		}
		for _, m := range href.FindAllStringSubmatch(string(a.body), -1) {
			l := m[1]
			if strings.HasPrefix(l, "/s/") || strings.HasPrefix(l, "/m/") || strings.HasPrefix(l, "/tg/") {
				continue
			}
			if l == "/mix" && pages["/mix"] == nil {
				continue // o site de teste não tem o mix ligado; o menu linka mesmo assim
			}
			checked++
			if w := get(s, http.MethodGet, l); w.Code != 200 {
				t.Errorf("%s linka %s, que dá %d", p, l, w.Code)
			}
		}
	}
	if checked == 0 {
		t.Fatal("nenhum link conferido")
	}
	if w := get(s, http.MethodGet, "/partida/duo-0"); w.Code != 200 || !strings.Contains(w.Body.String(), "tinha cheater · marcada por Alfa") {
		t.Fatalf("partida marcada sem página ou sem a marca: %d", w.Code)
	}
	if w := get(s, http.MethodGet, "/partida/duo-2"); w.Code != 200 || strings.Contains(w.Body.String(), "tinha cheater") {
		t.Fatalf("partida sem marca saiu marcada: %d", w.Code)
	}
}
