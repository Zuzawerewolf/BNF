package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func site(t testing.TB) *Site {
	t.Helper()
	s, err := New("https://exemplo.test", "aperfeitinhabot", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(stats.Build(fake.New(now).Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	return s
}

func get(s http.Handler, method, path string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestFormatValue(t *testing.T) {
	cases := []struct {
		v      float64
		u      stats.Unit
		digits int
		want   string
	}{
		{22841, stats.UnitPremier, 0, "22,841"},
		{950, stats.UnitPremier, 0, "950"},
		{1.432, stats.UnitSigned, 2, "+1.43"},
		{-0.5, stats.UnitSigned, 2, "-0.5"},
		{0, stats.UnitSigned, 2, "0"},
		{95, stats.UnitPlain, 0, "95"},
		{23.44, stats.UnitPercent, 1, "23.4%"},
		{0.567, stats.UnitFraction, 1, "56.7%"},
		{522.4, stats.UnitMs, 0, "522 ms"},
		{9.3, stats.UnitDegrees, 1, "9.3°"},
	}
	for _, c := range cases {
		if got := FormatValue(c.v, c.u, c.digits); got != c.want {
			t.Errorf("FormatValue(%v, %v, %d) = %q, queria %q", c.v, c.u, c.digits, got, c.want)
		}
	}
	if got := FormatPtr(nil, stats.UnitPlain, 0); got != "—" {
		t.Errorf("nulo tem que virar travessão, veio %q", got)
	}
}

func TestPremierTier(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for v, want := range map[float64]string{4999: "grey", 5000: "lightblue", 14999: "blue", 22000: "pink", 29999: "red", 30000: "gold"} {
		if got := PremierTier(f(v)); got != want {
			t.Errorf("PremierTier(%v) = %q, queria %q", v, got, want)
		}
	}
}

func TestAgo(t *testing.T) {
	for d, want := range map[time.Duration]string{time.Minute: "agora", 30 * time.Minute: "há 30 min", 5 * time.Hour: "há 5 h", 30 * time.Hour: "ontem"} {
		if got := ago(now.Add(-d), now); got != want {
			t.Errorf("ago(%v) = %q, queria %q", d, got, want)
		}
	}
}

func TestRoutes(t *testing.T) {
	s := site(t)
	for _, p := range []string{"/", "/ranks", "/mapas", "/clips", "/nota", "/player/" + fake.ID(1), "/player/" + fake.ID(6), "/player/" + fake.ID(7), "/robots.txt", "/favicon.ico", s.cssPath} {
		w := get(s, "GET", p)
		if w.Code != 200 {
			t.Errorf("GET %s = %d", p, w.Code)
		}
		if w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("GET %s sem CSP", p)
		}
	}
	for _, p := range []string{"/nada", "/player/123", "/s/../site.go", "/player/" + fake.ID(1) + "/x"} {
		if w := get(s, "GET", p); w.Code != 404 {
			t.Errorf("GET %s = %d, queria 404", p, w.Code)
		}
	}
	if w := get(s, "GET", "/ranks/"); w.Code != 301 || w.Header().Get("Location") != "/ranks" {
		t.Errorf("barra no fim deveria redirecionar: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := get(s, "POST", "/"); w.Code != 405 {
		t.Errorf("POST / = %d, queria 405", w.Code)
	}
	if w := get(s, "HEAD", "/"); w.Code != 200 || w.Body.Len() != 0 {
		t.Errorf("HEAD / = %d com %d bytes", w.Code, w.Body.Len())
	}
}

func TestClipsOnlyFromRoster(t *testing.T) {
	s := site(t)
	snap := fake.New(now).Snapshot(now)
	ok := allstar.Clip{ID: "ok", Title: "Ace na Mirage", SteamID: fake.ID(1), URL: "https://media2.allstar.gg/ok.mp4", Thumb: "https://media2.allstar.gg/ok.jpg", Duration: 20, CreatedAt: now}
	snap.Clips = []allstar.Clip{
		ok,
		{ID: "fora", Title: "Nao entra", SteamID: "76561198000000999", URL: "https://media2.allstar.gg/no.mp4", Thumb: "https://media2.allstar.gg/no.jpg"},
	}
	snap.Week = &allstar.Week{Clip: ok, Latest: []allstar.Clip{ok}}
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/clips").Body.String()
	if !strings.Contains(body, "Ace na Mirage") || strings.Contains(body, "Nao entra") || !strings.Contains(body, "https://media2.allstar.gg/ok.mp4") {
		t.Fatal("a página de clips não ficou só com quem está na lista")
	}
	if !strings.Contains(body, "https://t.me/share/url?url=") || strings.Contains(body, "t.me/aperfeitinhabot?start=") || !strings.Contains(body, ">Encaminhar<") || !strings.Contains(body, `data-tags="ace"`) || !strings.Contains(body, `data-filter="tag"`) {
		t.Fatal("o clipe não encaminha nem deixa filtrar a jogada")
	}
	if !strings.Contains(body, `class="row"`) || !strings.Contains(body, `class="shot"`) || !strings.Contains(body, `href="#c-ok"`) {
		t.Fatal("a lista de últimos não usa a linha com a capa")
	}
	if !strings.Contains(body, "https://allstar.gg/team/bad-news-furs/YaD-di2f?ref=609c909e92b92331538815c4") || !strings.Contains(body, "Entrar no time") {
		t.Fatal("a página de clips não tem o convite do time")
	}
	home := get(s, "GET", "/").Body.String()
	if !strings.Contains(home, "/clips#c-ok") || !strings.Contains(home, `data-reel="https://media2.allstar.gg/ok.mp4"`) || !strings.Contains(home, "poster=") {
		t.Fatal("a home não aponta para o clip nem reserva o vídeo")
	}
	if !strings.Contains(get(s, "GET", "/player/"+fake.ID(1)).Body.String(), "Ace na Mirage") {
		t.Fatal("a página do jogador não mostra o clip")
	}
	if strings.Contains(get(s, "GET", "/player/"+fake.ID(2)).Body.String(), "Ace na Mirage") {
		t.Fatal("o clip apareceu no jogador errado")
	}
}

func TestHealthzBeforeReady(t *testing.T) {
	s, err := New("https://exemplo.test", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if w := get(s, "GET", "/healthz"); w.Code != 503 {
		t.Errorf("healthz antes dos dados = %d, queria 503", w.Code)
	}
	if w := get(s, "GET", "/"); w.Code != 503 {
		t.Errorf("página antes dos dados = %d, queria 503", w.Code)
	}
	if w := get(s, "GET", s.cssPath); w.Code != 200 {
		t.Errorf("CSS tem que sair mesmo antes dos dados: %d", w.Code)
	}
	s.Update(stats.Build(fake.New(now).Snapshot(now), now), now)
	if w := get(s, "GET", "/healthz"); w.Code != 200 {
		t.Errorf("healthz depois dos dados = %d", w.Code)
	}
}

func TestETagAndGzip(t *testing.T) {
	s := site(t)
	plain := get(s, "GET", "/")
	gz := get(s, "GET", "/", "Accept-Encoding", "br, gzip")
	if gz.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("sem gzip com Accept-Encoding: gzip")
	}
	if plain.Header().Get("ETag") == gz.Header().Get("ETag") {
		t.Error("versão gzip precisa de ETag própria")
	}
	zr, err := gzip.NewReader(gz.Body)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(zr)
	if !bytes.Equal(raw, plain.Body.Bytes()) {
		t.Error("gzip não descomprime para o mesmo HTML")
	}
	if gz.Body.Len()*3 > plain.Body.Len() {
		t.Logf("gzip %d de %d bytes", gz.Body.Len(), plain.Body.Len())
	}
	if w := get(s, "GET", "/", "If-None-Match", plain.Header().Get("ETag")); w.Code != 304 || w.Body.Len() != 0 {
		t.Errorf("If-None-Match igual = %d", w.Code)
	}
	if w := get(s, "GET", "/", "Accept-Encoding", "gzip", "If-None-Match", gz.Header().Get("ETag")); w.Code != 304 {
		t.Errorf("If-None-Match gzip = %d", w.Code)
	}
	if w := get(s, "GET", "/", "Accept-Encoding", "gzip;q=0"); w.Header().Get("Content-Encoding") != "" {
		t.Error("gzip;q=0 recusa gzip")
	}
	if w := get(s, "GET", "/nada", "If-None-Match", "*"); w.Code != 404 {
		t.Errorf("404 não vira 304: %d", w.Code)
	}
}

func TestLeetifyGuidelines(t *testing.T) {
	s := site(t)
	home := get(s, "GET", "/").Body.String()
	for _, want := range []string{`href="https://leetify.com/"`, "leetify-light-bg.png", "leetify-dark-bg.png", "Data provided by Leetify"} {
		if !strings.Contains(home, want) {
			t.Errorf("home sem %q (atribuição do Leetify)", want)
		}
	}
	player := get(s, "GET", "/player/"+fake.ID(1)).Body.String()
	if !strings.Contains(player, "View on Leetify") || !strings.Contains(player, "https://leetify.com/app/profile/"+fake.ID(1)) {
		t.Error("página do jogador sem link View on Leetify")
	}
	if !strings.Contains(player, `aria-label="Rating comparado com a média da matilha"`) || !strings.Contains(player, "Winrate") {
		t.Error("página do jogador sem o gráfico de rating ou a taxa de vitória")
	}
	if strings.Contains(player, "preserveAspectRatio=\"none\"") {
		t.Error("o gráfico de forma não pode esticar fora da proporção")
	}
	mirage := get(s, "GET", "/mapas/de_mirage").Body.String()
	if !strings.Contains(mirage, "Alfa") || !strings.Contains(mirage, "href=\"/mapas\"") {
		t.Error("página do mapa sem a lista de quem jogou")
	}
	if regexp.MustCompile(`Aim[^<]*</[^>]+>\s*<[^>]+>\s*88%`).MatchString(player) || strings.Contains(player, ">88%<") {
		t.Error("Aim não leva %")
	}
	if strings.Contains(home, "Cega o próprio time") {
		t.Error("métrica do Leetify renomeada")
	}
}

func TestNoScriptsAndSafeOutput(t *testing.T) {
	w := fake.New(now)
	w.Players[fake.ID(1)].Friend.Nome = `<script>alert(1)</script>`
	s, _ := New("https://exemplo.test", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Update(stats.Build(w.Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/", "/ranks", "/mapas", "/nota", "/player/" + fake.ID(1)} {
		body := get(s, "GET", p).Body.String()
		if strings.Contains(body, "<script>alert") || strings.Contains(body, "alert(1)</script>") {
			t.Errorf("%s não escapou o nome", p)
		}
		if strings.Count(body, "<script") != 1 || !strings.Contains(body, `src="/s/clip.`) {
			t.Errorf("%s deveria ter só o script de copiar o link", p)
		}
	}
}

func TestPrivatePlayerShowsNoData(t *testing.T) {
	s := site(t)
	body := get(s, "GET", "/player/"+fake.ID(6)).Body.String()
	if !strings.Contains(body, "privado") {
		t.Error("página de perfil privado devia explicar que está privado")
	}
}

func TestServeWhileUpdating(t *testing.T) {
	s := site(t)
	v := stats.Build(fake.New(now).Snapshot(now), now)
	stop := make(chan struct{})
	errs := make(chan string, 100)
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				for _, p := range []string{"/", "/ranks", "/player/" + fake.ID(2)} {
					if w := get(s, "GET", p, "Accept-Encoding", "gzip"); w.Code != 200 || w.Body.Len() == 0 {
						errs <- p
					}
				}
			}
		}()
	}
	for range 20 {
		if err := s.Update(v, now); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
	close(errs)
	for p := range errs {
		t.Errorf("%s falhou durante a troca de páginas", p)
	}
}

func BenchmarkServeHome(b *testing.B) {
	s := site(b)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", "gzip")
		for pb.Next() {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
		}
	})
}

func BenchmarkUpdate(b *testing.B) {
	s := site(b)
	v := stats.Build(fake.New(now).Snapshot(now), now)
	for b.Loop() {
		s.Update(v, now)
	}
}

func TestPlayerShowsSteamNumbers(t *testing.T) {
	s := site(t)
	body := get(s, "GET", "/player/"+fake.ID(1)).Body.String()
	if !strings.Contains(body, "Na Steam") || !strings.Contains(body, "K/D de carreira") {
		t.Fatal("perfil sem o bloco da Steam")
	}
	if !strings.Contains(get(s, "GET", "/ranks").Body.String(), "Horas nas últimas 2 semanas") {
		t.Fatal("ranks sem o rank da Steam")
	}
}
