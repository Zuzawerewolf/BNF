package web

import (
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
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
