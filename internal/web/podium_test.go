package web

import (
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func TestHomePodiumSwitchAndBest(t *testing.T) {
	s := site(t)
	body := get(s, "GET", "/").Body.String()
	for _, want := range []string{
		// troca sem JS: dois radios do mesmo grupo, um marcado, e um rótulo para cada
		`type="radio" name="podio" id="podio-nota" class="podsw-in" checked`,
		`type="radio" name="podio" id="podio-best" class="podsw-in"`,
		`<label for="podio-nota">Nota do Grupo</label>`,
		`<label for="podio-best">Melhores individualmente</label>`,
		`class="podsw-panel podsw-nota"`, `class="podsw-panel podsw-best"`,
		// as duas versões do pódio estão no HTML
		`Leetify Rating`, `class="pod-match" href="/partida/`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("home sem %q", want)
		}
	}
	// brilho só no 1º de cada pódio
	if n := strings.Count(body, `class="pod-glint"`); n != 2 {
		t.Errorf("%d brilhos, queria 2 (um por pódio)", n)
	}
	if n := strings.Count(body, `class="card pod pod-best`); n != 3 {
		t.Errorf("%d cartões de melhores partidas, queria 3", n)
	}
	// a pessoa do 1º lugar não se repete entre os três lugares
	best := body[strings.Index(body, `class="podsw-panel podsw-best"`):]
	best = best[:strings.Index(best, `podsw-note`)]
	seen := map[string]bool{}
	for _, part := range strings.Split(best, `class="pod-who" href="/player/`)[1:] {
		id := part[:strings.Index(part, `"`)]
		if seen[id] {
			t.Errorf("%s aparece duas vezes no pódio de melhores partidas", id)
		}
		seen[id] = true
	}
	if len(seen) != 3 {
		t.Errorf("%d pessoas no pódio, queria 3", len(seen))
	}
}

func TestHomePodiumNeedsThreeBest(t *testing.T) {
	snap := fake.New(now).Snapshot(now)
	v := stats.Build(snap, now)
	// só duas pessoas com partida: o pódio de melhores some e fica a Nota do Grupo, sem troca
	for _, p := range v.Players {
		if p.ID != fake.ID(1) && p.ID != fake.ID(2) {
			p.Matches = nil
		}
	}
	v.Feed = nil
	for _, p := range v.Players[:2] {
		for _, m := range p.Matches {
			v.Feed = append(v.Feed, stats.FeedItem{MatchID: m.ID, At: m.FinishedAt, Map: m.Map, DataSource: m.DataSource,
				Players: []stats.FeedPlayer{{ID: p.ID, Rating: m.Rating}}})
		}
	}
	s := site(t)
	if err := s.Update(v, now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/").Body.String()
	if strings.Contains(body, `podio-best`) || strings.Contains(body, `class="podsw-panel podsw-best"`) {
		t.Error("com menos de três melhores partidas o pódio não pode aparecer")
	}
	if !strings.Contains(body, `class="podsw-panel podsw-nota"`) {
		t.Error("sumiu o pódio da Nota do Grupo")
	}
}

func TestHomeClipShowsAvatar(t *testing.T) {
	s := site(t)
	snap := fake.New(now).Snapshot(now)
	snap.Clips = []allstar.Clip{{ID: "a", Title: "Ace na Mirage", SteamID: fake.ID(1), URL: "https://media2.allstar.gg/a.mp4",
		Thumb: "https://media2.allstar.gg/a.jpg", Duration: 20, CreatedAt: now.Add(-time.Hour), Tags: allstar.TagsFrom("Ace na Mirage")}}
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/").Body.String()
	i := strings.Index(body, `class="clip-tease"`)
	if i < 0 {
		t.Fatal("home sem clip")
	}
	card := body[i : i+strings.Index(body[i:], `</a>`)]
	if !strings.Contains(card, `class="tease-who"`) || !strings.Contains(card, `class="av sm"`) || !strings.Contains(card, "avatars.steamstatic.com") {
		t.Errorf("o clip da home precisa mostrar o avatar de quem fez: %s", card)
	}
}
