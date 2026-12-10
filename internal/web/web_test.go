package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"math"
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
	"github.com/Zuzawerewolf/BNF/internal/store"
)

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func site(t testing.TB) *Site {
	t.Helper()
	s, err := New("https://exemplo.test", "BadNewsFursapp", slog.New(slog.NewTextHandler(io.Discard, nil)))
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
	// Sem o envio de clipes ligado o site não aceita escrita nenhuma.
	for _, p := range []string{"/", "/clips", "/nota", "/player/" + fake.ID(1)} {
		if w := get(s, "POST", p); w.Code != 405 {
			t.Errorf("POST %s = %d, queria 405", p, w.Code)
		}
	}
	for _, p := range []string{"/enviar", "/m/aaaaaaaaaa.mp4"} {
		if w := get(s, "POST", p); w.Code != 404 {
			t.Errorf("POST %s com o envio desligado = %d, queria 404", p, w.Code)
		}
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
	if !strings.Contains(body, "https://t.me/BadNewsFursapp?start=c_ok") || strings.Contains(body, "https://t.me/share/url?url=") || !strings.Contains(body, ">Encaminhar<") || !strings.Contains(body, `data-tags="ace"`) || !strings.Contains(body, `data-filter="tag"`) {
		t.Fatal("o clipe não abre a bot para mandar o vídeo, ou não deixa filtrar a jogada")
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

var scriptTag = regexp.MustCompile(`<script\b[^>]*>`)

// hasInlineScript é verdade se alguma tag <script> não aponta para um arquivo (src).
func hasInlineScript(body string) bool {
	for _, tag := range scriptTag.FindAllString(body, -1) {
		if !strings.Contains(tag, ` src="`) {
			return true
		}
	}
	return false
}

func TestNoScriptsAndSafeOutput(t *testing.T) {
	w := fake.New(now)
	w.Players[fake.ID(1)].Friend.Nome = `<script>alert(1)</script>`
	s, _ := New("https://exemplo.test", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Update(stats.Build(w.Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/", "/ranks", "/mapas", "/nota", "/clips", "/mix", "/player/" + fake.ID(1)} {
		body := get(s, "GET", p).Body.String()
		if strings.Contains(body, "<script>alert") || strings.Contains(body, "alert(1)</script>") {
			t.Errorf("%s não escapou o nome", p)
		}
		want := 1
		if strings.HasPrefix(p, "/player/") {
			want = 2 // clip.js e charts.js
		}
		if strings.Count(body, "<script") != want || !strings.Contains(body, `src="/s/clip.`) || (want == 2) != strings.Contains(body, `src="/s/charts.`) {
			t.Errorf("%s deveria ter exatamente %d script(s) externos (clip.js e, no jogador, charts.js)", p, want)
		}
		if hasInlineScript(body) {
			t.Errorf("%s tem script inline", p)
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

func TestInsightsSectionAndBans(t *testing.T) {
	s := site(t)
	one := get(s, "GET", "/player/"+fake.ID(1)).Body.String()
	for _, want := range []string{`data-ix`, `Partida a partida`, `data-metric="rating"`, `Rating por área`, `CT vs T`,
		"média da matilha", "Partidas com banido", "só avisa que a partida teve alguém banido", "Multi-kills", "Quando joga", "Sequência de resultados",
		"então não dá para tirar", `<span class="tag ours">` + stats.Version + `</span>`} {
		if !strings.Contains(one, want) {
			t.Errorf("perfil sem %q", want)
		}
	}
	three := get(s, "GET", "/player/"+fake.ID(3)).Body.String()
	if !strings.Contains(three, "delta-faceit") || !strings.Contains(three, "desde 02/03/2024") || !strings.Contains(three, "FACEIT") {
		t.Error("o ban do perfil não apareceu")
	}
	// Ninguém sem ban no perfil recebe o texto de ban.
	if strings.Contains(one, "delta-faceit") || !strings.Contains(one, "não registra nenhum ban") {
		t.Error("ban do perfil errado no jogador 1")
	}
	// No perfil, o rótulo da média diz que é da matilha e a posição aparece.
	if !strings.Contains(one, "média da matilha 6") || !strings.Contains(one, "1º de 5") {
		t.Error("a média da matilha não está explícita com posição")
	}
	if !strings.Contains(one, `title="Média da matilha:`) || !strings.Contains(one, "tracejado = média da matilha") {
		t.Error("título das barras mudou")
	}
}

// Nenhum gráfico pode vazar NaN, Inf nem SVG desbalanceado, em nenhum perfil (inclusive com 1 partida ou nenhuma).
func TestInsightsSVGSane(t *testing.T) {
	w := fake.New(now)
	w.Players[fake.ID(2)].Matches = nil // sem partidas
	w.Players[fake.ID(4)].Matches = w.Players[fake.ID(4)].Matches[:1]
	w.Players[fake.ID(1)].Matches[0].MapName = `de_"<b>x</b>&`
	s, _ := New("https://exemplo.test", "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Update(stats.Build(w.Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 8; i++ {
		path := "/player/" + fake.ID(i)
		r := get(s, "GET", path)
		if r.Code != 200 {
			t.Fatalf("%s = %d", path, r.Code)
		}
		body := r.Body.String()
		for _, bad := range []string{"NaN", "+Inf", "-Inf", ">Inf<", `"Inf"`, "<nil>", "%!"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s vazou %q", path, bad)
			}
		}
		if strings.Count(body, "<svg") != strings.Count(body, "</svg>") {
			t.Errorf("%s com SVG desbalanceado", path)
		}
		if strings.Contains(body, "<b>x</b>") {
			t.Errorf("%s não escapou o nome do mapa", path)
		}
	}
}

func TestTrendPeriodsAndPoints(t *testing.T) {
	s := site(t)
	body := get(s, "GET", "/player/"+fake.ID(3)).Body.String() // 12 partidas: períodos 10 e Todas
	if !strings.Contains(body, `data-period="10"`) || strings.Contains(body, `data-period="20"`) {
		t.Error("só deve haver período 10 e Todas com 12 partidas")
	}
	if strings.Count(body, `class="ix-pt ix-tip`) < 12 {
		t.Error("pontos do gráfico de tendência faltando")
	}
	if !strings.Contains(body, `tabindex="0"`) || !strings.Contains(body, `role="group" aria-label="Variação do Leetify Rating por partida`) {
		t.Error("gráfico sem foco e descrição")
	}
}

func TestChartHelpers(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if cf(v) != "0" {
			t.Errorf("cf(%v) = %q", v, cf(v))
		}
	}
	if hbars("x", nil, ixBarOpt{}) != "" {
		t.Error("barras sem itens devem sair vazias")
	}
	one := hbars("x", []ixBar{{Label: "A", Has: true, Val: 0, Tip: "t", Text: "0"}, {Label: "B", Tip: "t", Text: "—"}}, ixBarOpt{})
	if strings.Contains(string(one), "NaN") || strings.Contains(string(one), "Inf") {
		t.Error("barras com valores zerados quebraram")
	}
	if got := niceTicks(0, 1); len(got) < 3 || got[0] != 0 {
		t.Errorf("ticks: %v", got)
	}
	if got := fmtDiff(-30, stats.UnitMs, 0); got != "-30 ms" {
		t.Errorf("fmtDiff = %q", got)
	}
	if got := fmtDiff(4.25, stats.UnitPercent, 1); got != "+4.3 pp" && got != "+4.2 pp" {
		t.Errorf("fmtDiff = %q", got)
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

func TestLobbyRedirect(t *testing.T) {
	s := site(t)
	w := get(s, "GET", "/lobby/76561198000000001?l=109775241234567890")
	if w.Code != http.StatusFound || w.Header().Get("Location") != "steam://joinlobby/730/109775241234567890/76561198000000001" {
		t.Fatalf("lobby: %d %s", w.Code, w.Header().Get("Location"))
	}
	for _, bad := range []string{"/lobby/abc?l=1", "/lobby/76561198000000001?l=javascript:x", "/lobby/76561198000000001"} {
		if get(s, "GET", bad).Code != http.StatusNotFound {
			t.Errorf("%s devia dar 404", bad)
		}
	}
	if !strings.Contains(get(s, "GET", "/").Body.String(), "Outro fato") {
		t.Error("home sem o fun fact do dia")
	}
}

func TestRanksPageHasHLTVAndADR(t *testing.T) {
	body := get(site(t), "GET", "/ranks").Body.String()
	for _, id := range []string{`id="hltv1"`, `id="adr"`, `id="horas2w"`, `id="clutch"`} {
		if !strings.Contains(body, id) {
			t.Errorf("página de ranks sem %s", id)
		}
	}
}

func TestFxFireAndIceAtThree(t *testing.T) {
	cases := map[int]string{2: "", 3: " fx-fire", 9: " fx-fire", -1: "", -2: "", -3: " fx-ice", -4: " fx-ice", -9: " fx-ice", 0: ""}
	for n, want := range cases {
		if got := fx(&stats.Player{Streak: n}); got != want {
			t.Errorf("sequência %d: %q, queria %q", n, got, want)
		}
	}
}

func TestPartidaBothTeamsUsePackNames(t *testing.T) {
	snap := fake.New(now).Snapshot(now)
	const mid = "duo-00-test"
	for _, e := range snap.Entries {
		if e == nil {
			continue
		}
		for i := range e.Matches {
			if e.Matches[i].ID == "duo-0" {
				e.Matches[i].ID = mid
			}
		}
	}
	snap.Boards = map[string]store.MatchBoard{mid: {
		ID: mid, Map: "de_mirage", DataSource: "matchmaking", FinishedAt: now.Add(-time.Hour),
		Scores: []store.BoardScore{{Team: 2, Score: 13}, {Team: 3, Score: 7}},
		Players: []store.BoardPlayer{
			{ID: fake.ID(1), Name: "steam_alfa", Team: 2, Kills: 28, Deaths: 15, Assists: 4, Rounds: 20, Damage: 2000, Rating: fakePtr(0.1), FlashFoe: 8, Preaim: fakePtr(8.2), Reaction: fakePtr(0.48), Accuracy: fakePtr(0.42), CTRating: fakePtr(0.08), TRating: fakePtr(0.02), TradeKills: 4, TradeOpp: 6},
			{ID: fake.ID(2), Name: "steam_bravo", Team: 2, Kills: 18, Deaths: 15, Rounds: 20, Damage: 1500, FlashFoe: 3, Preaim: fakePtr(9.4), Reaction: fakePtr(0.52), Accuracy: fakePtr(0.36), CTRating: fakePtr(0.01), TRating: fakePtr(-0.02), TradeKills: 2, TradeOpp: 5},
			{ID: fake.ID(4), Name: "steam_delta", Team: 3, Kills: 10, Deaths: 18, Rounds: 20, Damage: 900, FlashFoe: 2, Preaim: fakePtr(11), Reaction: fakePtr(0.6), Accuracy: fakePtr(0.3), CTRating: fakePtr(-0.04), TRating: fakePtr(-0.08), TradeKills: 1, TradeOpp: 4},
			{ID: "76561198000000999", Name: "steam_fora", Team: 3, Kills: 8, Deaths: 16, Rounds: 20, Damage: 700, FlashFoe: 1, Preaim: fakePtr(12), Reaction: fakePtr(0.62), Accuracy: fakePtr(0.28), CTRating: fakePtr(-0.1), TRating: fakePtr(-0.05), TradeKills: 1, TradeOpp: 5},
		},
	}}
	snap.Clips = []allstar.Clip{{
		ID: "jogada", Title: "AWP 4K on a Force Buy", SteamID: fake.ID(1),
		URL: "https://media2.allstar.gg/clips/jogada.mp4", Play: 40, Match: mid, CreatedAt: now,
	}, {
		ID: "pior", Title: "eco", SteamID: fake.ID(2),
		URL: "https://media2.allstar.gg/clips/eco.mp4", Play: 5, Match: mid, CreatedAt: now,
	}, {
		ID: "outro-jogo", Title: "não é dessa", SteamID: fake.ID(1),
		URL: "https://media2.allstar.gg/clips/outro.mp4", Play: 99, Match: "outra-partida", CreatedAt: now,
	}}
	v := stats.Build(snap, now)
	s, err := New("https://exemplo.test", "BadNewsFursapp", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(v, now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/partida/"+mid).Body.String()
	for _, want := range []string{"A matilha", "Do outro lado", "Alfa", "Bravo", "Delta", "steam_fora",
		"Lado a lado", "foi melhor em", "Quem carregou", "Alfa fez 28. Nem Noé.", "Jogada da partida", "AWP 4K on a Force Buy", "https://media2.allstar.gg/clips/jogada.mp4", "Flash no inimigo", "Preaim", "Time to Damage", "Accuracy (Enemy Spotted)", "Rating no CT"} {
		if !strings.Contains(body, want) {
			t.Errorf("faltou %q", want)
		}
	}
	if strings.Contains(body, "não é dessa") || strings.Contains(body, "eco.mp4") {
		t.Error("a página mostrou clipe de outro jogo ou a jogada pior")
	}
	for _, banned := range []string{"steam_alfa", "steam_bravo", "steam_delta"} {
		if strings.Contains(body, banned) {
			t.Errorf("a página usou o nome da Steam %q", banned)
		}
	}
	if get(s, "GET", "/skins").Code != 404 {
		t.Error("/skins ainda existe")
	}
}

func TestMatchClipUsesCreatedWhenPlayedAtIsLate(t *testing.T) {
	at := now.Add(-time.Hour)
	v := &stats.View{
		Feed: []stats.FeedItem{{
			MatchID: "cache-1", At: at,
			Players: []stats.FeedPlayer{{ID: fake.ID(1)}},
		}, {
			MatchID: "depois", At: at.Add(50 * time.Minute),
			Players: []stats.FeedPlayer{{ID: fake.ID(1)}},
		}},
		Clips: []allstar.Clip{{
			ID: "m4", Title: "M4A4 4K", SteamID: fake.ID(1),
			URL: "https://media2.allstar.gg/clips/m4.mp4", Play: 80,
			PlayedAt: at.Add(26 * time.Minute), CreatedAt: at.Add(30 * time.Minute),
		}, {
			ID: "outro", Title: "do jogo seguinte", SteamID: fake.ID(1),
			URL: "https://media2.allstar.gg/clips/next.mp4", Play: 90,
			PlayedAt: at.Add(70 * time.Minute), CreatedAt: at.Add(80 * time.Minute),
		}},
	}
	c, ok := matchClip(v, "cache-1")
	if !ok || c.ID != "m4" {
		t.Fatalf("a jogada da cache: %+v ok=%v", c, ok)
	}
	c, ok = matchClip(v, "depois")
	if !ok || c.ID != "outro" {
		t.Fatalf("a jogada do jogo seguinte: %+v ok=%v", c, ok)
	}
}

func fakePtr(v float64) *float64 { return &v }

func TestWeekClipsPreferThisWeek(t *testing.T) {
	v := &stats.View{Week: &allstar.Week{Clip: allstar.Clip{ID: "semana"}}, Clips: []allstar.Clip{
		{ID: "velho-bom", Play: 99, CreatedAt: now.Add(-30 * 24 * time.Hour)},
		{ID: "novo-fraco", Play: 10, CreatedAt: now.Add(-2 * 24 * time.Hour)},
		{ID: "semana", Play: 20, CreatedAt: now.Add(-3 * 24 * time.Hour)},
		{ID: "novo-bom", Play: 50, CreatedAt: now.Add(-1 * 24 * time.Hour)},
	}}
	got := weekClips(v, now, 4)
	ids := []string{got[0].ID, got[1].ID, got[2].ID, got[3].ID}
	if strings.Join(ids, ",") != "semana,novo-bom,novo-fraco,velho-bom" {
		t.Fatalf("ordem: %v", ids)
	}
}

// Caso real (10/12): a Mirage com prorrogação ainda não tinha chegado do Leetify e o clipe
// "AK-47 3K in Overtime" foi parar na Cache de 13 a 0, a partida anterior.
func TestMatchClipWaitsForTheRightMatch(t *testing.T) {
	cache := stats.FeedItem{MatchID: "cache-13-0", At: now.Add(-3 * time.Hour), MyScore: 13, TheirScore: 0,
		Players: []stats.FeedPlayer{{ID: fake.ID(1)}}}
	clip := allstar.Clip{ID: "ot", Title: "AK-47 3K in Overtime", SteamID: fake.ID(1),
		URL: "https://media2.allstar.gg/clips/ot.mp4", Play: 110,
		PlayedAt: cache.At.Add(84 * time.Minute), CreatedAt: cache.At.Add(101 * time.Minute)}
	v := &stats.View{Feed: []stats.FeedItem{cache}, Clips: []allstar.Clip{clip}}
	if c, ok := matchClip(v, cache.MatchID); ok {
		t.Fatalf("antes da Mirage chegar, o clipe não é da Cache: %+v", c)
	}
	mirage := stats.FeedItem{MatchID: "mirage-14-16", At: cache.At.Add(30 * time.Minute), MyScore: 14, TheirScore: 16,
		Players: []stats.FeedPlayer{{ID: fake.ID(1)}}}
	v.Feed = []stats.FeedItem{mirage, cache}
	if c, ok := matchClip(v, mirage.MatchID); !ok || c.ID != "ot" {
		t.Fatalf("com a Mirage no feed, o clipe é dela: %+v %v", c, ok)
	}
	if _, ok := matchClip(v, cache.MatchID); ok {
		t.Fatal("e a Cache continua sem ele")
	}
}
