package web

import (
	"bytes"
	"html"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

func TestClipsPageUI(t *testing.T) {
	s := site(t)
	snap := fake.New(now).Snapshot(now)
	mk := func(id, title string, who int, dur int) allstar.Clip {
		return allstar.Clip{ID: id, Title: title, SteamID: fake.ID(who), URL: "https://media2.allstar.gg/" + id + ".mp4", Thumb: "https://media2.allstar.gg/" + id + ".jpg", Duration: dur, Views: 7, CreatedAt: now.Add(-time.Duration(dur) * time.Hour), Tags: allstar.TagsFrom(title)}
	}
	week := mk("sem", "Clutch 1v3 na Inferno", 1, 75)
	snap.Clips = []allstar.Clip{week, mk("a", "Ace na Mirage", 1, 20), mk("b", "Faca no meio", 2, 9)}
	snap.Week = &allstar.Week{Clip: week, Latest: snap.Clips[:2], From: now.AddDate(0, 0, -7), To: now}
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/clips").Body.String()
	for _, want := range []string{
		`id="h-semana"`, `class="clip is-hero"`, `id="c-sem"`, `id="c-a"`, `id="c-b"`,
		`data-clips-ui`, `id="clips-sort"`, `id="clips-count"`, `id="clips-none"`, `data-clear`,
		`aria-pressed="true"`, `data-value="` + fake.ID(2) + `"`, `data-value="clutch"`,
		`<span class="dur" title="Duração">1:15</span>`, `<span class="ktag">ACE</span>`, `data-share`,
		`class="act" data-copy="https://allstar.gg/clip?clip=a"`, `preload="none"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("a página de clips perdeu %q", want)
		}
	}
	// Na grade só Encaminhar e Copiar link ficam à vista; o resto vai para o menu e a tela cheia vira ícone.
	grid := body[strings.Index(body, `data-clips>`):]
	if n := strings.Count(grid, `<details class="more-acts">`); n != 3 {
		t.Errorf("cada card da grade devia ter o menu de mais ações, vieram %d", n)
	}
	if strings.Contains(grid, `<span class="lbl">Tela cheia</span>`) || !strings.Contains(grid, `class="fs" data-full`) {
		t.Error("na grade a tela cheia é só o ícone sobre o vídeo")
	}
	hero := body[strings.Index(body, `class="clip is-hero"`):strings.Index(body, `data-clips-ui`)]
	if strings.Contains(hero, "more-acts") || !strings.Contains(hero, "Tela cheia") || !strings.Contains(hero, "Copiar vídeo") {
		t.Error("o clip da semana mantém todas as ações à vista")
	}
	if strings.Count(body, `id="c-sem"`) != 1 {
		t.Error("o clip da semana repetiu a âncora")
	}
	if strings.Contains(body, "autoplay") {
		t.Error("o vídeo não pode tocar sozinho")
	}
	if clipDur(5) != "0:05" || clipDur(125) != "2:05" {
		t.Errorf("duração mal formatada: %s %s", clipDur(5), clipDur(125))
	}
}

func TestEncaminharSaiComURLCru(t *testing.T) {
	encURL := "https%3A%2F%2Fmedia2.allstar.gg%2F68c78a274ea698cf9b96a75e%2Fclips%2F6b1758159fe3c7748460441f.mp4"
	encText := "Clip+da+matilha%2C+Toberal%3A+Allstar+Autocapture%3A+AWP+4K+on+a+Force+Buy"
	rawURL, err := url.QueryUnescape(encURL)
	if err != nil {
		t.Fatal(err)
	}
	rawText, err := url.QueryUnescape(encText)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rawURL, "https://media2.allstar.gg/") || !strings.Contains(rawURL, "/6b1758159fe3c7748460441f.mp4") {
		t.Fatalf("url: %s", rawURL)
	}
	if rawText != "Clip da matilha, Toberal: Allstar Autocapture: AWP 4K on a Force Buy" || strings.Contains(rawText, "%3A") || strings.Contains(rawText, "+") {
		t.Fatalf("legenda: %s", rawText)
	}
	href := string(telegramShare(rawURL, rawText))
	if !strings.Contains(href, encURL) || !strings.Contains(href, encText) || strings.Contains(href, "%253A") || strings.Contains(href, "%252F") {
		t.Fatalf("encode duplicado: %s", href)
	}
	u, err := url.Parse(href)
	if err != nil {
		t.Fatal(err)
	}
	if u.Query().Get("url") != rawURL || u.Query().Get("text") != rawText {
		t.Fatalf("o Telegram receberia %q / %q", u.Query().Get("url"), u.Query().Get("text"))
	}
	// Um % de verdade no título fica %25 uma vez, e volta a ser % depois de um unescape.
	pct := string(telegramShare("https://media2.allstar.gg/x.mp4", "100% no eco"))
	if got := mustQuery(t, pct).Get("text"); got != "100% no eco" || strings.Contains(pct, "%2525") {
		t.Fatalf("porcento: %s -> %q", pct, got)
	}

	s := site(t)
	snap := fake.New(now).Snapshot(now)
	id := snap.Friends[0].Steam64ID
	snap.Friends[0].Nome = "Toberal"
	snap.Clips = []allstar.Clip{{
		ID: "awp", Title: "Allstar Autocapture: AWP 4K on a Force Buy", SteamID: id,
		URL: rawURL, Thumb: "https://media2.allstar.gg/x.jpg", CreatedAt: now,
	}}
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	body := html.UnescapeString(get(s, "GET", "/clips").Body.String())
	if !strings.Contains(body, href) || strings.Contains(body, "%253A") {
		t.Fatal("a página de clips ainda manda o encaminhar com escape dobrado")
	}
}

func mustQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

// Os clipes da galera entram na mesma grade, com o mesmo card, e ganham o filtro "Da galera".
func TestClipsPageWithSubs(t *testing.T) {
	s, st := uploadSite(t)
	vid, err := st.Add(subs.Clip{SteamID: fake.ID(2), Title: "Ace de deagle"}, bytes.NewReader(mp4()), subs.MaxVideo, now)
	if err != nil {
		t.Fatal(err)
	}
	link, err := st.Add(subs.Clip{SteamID: fake.ID(1), Title: "Clutch 1v3", Link: "https://youtu.be/abcDEF12345"}, nil, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	snap := fake.New(now).Snapshot(now)
	snap.Clips = []allstar.Clip{{ID: "a", Title: "Ace na Mirage", SteamID: fake.ID(1), URL: "https://media2.allstar.gg/a.mp4", Thumb: "https://media2.allstar.gg/a.jpg", Duration: 20, CreatedAt: now, Tags: allstar.TagsFrom("Ace na Mirage")}}
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/clips").Body.String()
	for _, want := range []string{
		`id="m-` + vid.ID + `"`, `src="/m/` + vid.File + `"`, `id="m-` + link.ID + `"`, "Abrir no YouTube",
		`data-value="enviado"`, `<span class="t">Da galera</span><span class="n">2</span>`,
		`data-copy="https://exemplo.test/clips#m-` + vid.ID + `"`, `data-copy="https://exemplo.test/m/` + vid.File + `"`,
		`id="clip-q"`, `href="/enviar"`, ">da galera<",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("a página de clips com clipes da galera perdeu %q", want)
		}
	}
	grid := body[strings.Index(body, `data-clips>`):]
	if n := strings.Count(grid, `<details class="more-acts">`); n != 3 {
		t.Errorf("o card da galera também usa o menu de mais ações: vieram %d menus para 3 clipes", n)
	}
	if !strings.Contains(body, `Mostrando <b>3</b> de 3 clipes`) {
		t.Error("a contagem tinha que somar o Allstar e a galera")
	}
}
