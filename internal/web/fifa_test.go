package web

import (
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func fifaPlayer(score *float64) *stats.Player {
	f := func(v float64) *float64 { return &v }
	return &stats.Player{
		ID: fake.ID(1), Name: "Alfa <b>", Status: leetify.StatusOK,
		Profile: &leetify.Profile{
			Rating: leetify.Rating{Aim: f(88.4), Positioning: f(70), Utility: f(60), Clutch: f(0.08), Opening: f(-0.002)},
			Stats:  leetify.Stats{Preaim: f(7)},
		},
		Score: &stats.Score{Value: score},
	}
}

func TestFifaTierLimits(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		score   float64
		tier    string
		overall int
	}{
		{100, "icon", 99}, {90, "icon", 90}, {89.99, "totw", 89}, {80, "totw", 80},
		{79.9, "preta", 79}, {70, "preta", 70}, {50, "ouro", 50}, {49.9, "prata", 49},
		{30, "prata", 30}, {29.9, "fogo", 29}, {0, "fogo", 0}, {-3, "fogo", 0},
	} {
		c0 := cardFor(fifaPlayer(f(c.score)))
		if c0 == nil {
			t.Fatalf("nota %v ficou sem carta", c.score)
		}
		if c0.Tier != c.tier || c0.Overall != c.overall {
			t.Errorf("nota %v: faixa %q overall %d, queria %q %d", c.score, c0.Tier, c0.Overall, c.tier, c.overall)
		}
	}
}

func TestFifaNoCard(t *testing.T) {
	nan := math.NaN()
	if cardFor(fifaPlayer(nil)) != nil {
		t.Error("sem nota não pode ter carta")
	}
	if cardFor(fifaPlayer(&nan)) != nil {
		t.Error("nota NaN não pode ter carta")
	}
	p := fifaPlayer(nil)
	p.Score = nil
	p.Guest = true
	if cardFor(p) != nil {
		t.Error("convidado não tem carta")
	}
	v := 75.0
	p = fifaPlayer(&v)
	p.Status = leetify.StatusPrivate
	if cardFor(p) != nil {
		t.Error("perfil privado não tem carta")
	}
	if cardFor(nil) != nil {
		t.Error("jogador nil")
	}
}

func TestFifaAttrs(t *testing.T) {
	v := 83.0
	c := cardFor(fifaPlayer(&v))
	want := map[string]int{"AIM": 88, "POS": 70, "UTL": 60, "CLU": 45, "OPN": 49, "PRE": 65}
	for _, a := range c.Attrs {
		if !a.OK || a.Value != want[a.Key] {
			t.Errorf("%s = %d (ok %v), queria %d", a.Key, a.Value, a.OK, want[a.Key])
		}
	}
	if c.Role != "RIF" {
		t.Errorf("papel %q, queria RIF (AIM é o maior)", c.Role)
	}
	if !strings.Contains(c.Label, "Alfa <b>: 83, faixa TOTW, papel Rifler. AIM 88") {
		t.Errorf("aria-label: %q", c.Label)
	}

	// valor ausente vira travessão, não 0, e fica fora do papel
	p := fifaPlayer(&v)
	p.Profile.Rating.Aim = nil
	nan := math.NaN()
	p.Profile.Rating.Clutch = &nan
	big := 0.2
	p.Profile.Rating.Opening = &big
	c = cardFor(p)
	for _, a := range c.Attrs {
		switch a.Key {
		case "AIM", "CLU":
			if a.OK || a.Text() != "—" {
				t.Errorf("%s ausente apareceu como %q", a.Key, a.Text())
			}
		case "OPN":
			if a.Value != 99 {
				t.Errorf("OPN tem teto 99, veio %d", a.Value)
			}
		}
	}
	if c.Role != "ENT" {
		t.Errorf("papel %q, queria ENT (OPN 99)", c.Role)
	}
	if !strings.Contains(c.Label, "AIM sem dado") {
		t.Errorf("aria-label sem o dado ausente: %q", c.Label)
	}

	// nenhum atributo: carta sem papel
	p = fifaPlayer(&v)
	p.Profile.Rating = leetify.Rating{}
	p.Profile.Stats = leetify.Stats{}
	if c = cardFor(p); c.Role != "" {
		t.Errorf("sem atributo não tem papel, veio %q", c.Role)
	}
}

func TestFifaPage(t *testing.T) {
	s := site(t)
	for i := 1; i <= 5; i++ {
		body := get(s, "GET", "/player/"+fake.ID(i)).Body.String()
		if !strings.Contains(body, `class="hero has-fifa"`) || !strings.Contains(body, `class="fifa t-`) {
			t.Errorf("jogador %d sem carta", i)
			continue
		}
		card := body[strings.Index(body, `<figure class="fifa-wrap w-`):]
		card = card[:strings.Index(card, "</figure>")]
		for _, want := range []string{`role="img"`, `aria-label="Carta de `, `<span class="tag ours">` + stats.Version + `</span>`, `<dl class="fifa-at">`, `<dt>AIM</dt>`} {
			if !strings.Contains(card, want) {
				t.Errorf("jogador %d: carta sem %q", i, want)
			}
		}
		// nada das imagens de referência: só a foto da Steam (ou iniciais) entra como <img
		if strings.Count(card, "<img") > 1 || strings.Contains(card, ".png") || strings.Contains(card, "base64") || strings.Contains(strings.ToUpper(card), "FUT") {
			t.Errorf("jogador %d: carta com imagem ou marca externa", i)
		}
		// a foto da carta é a mesma da foto de perfil do hero
		src := regexp.MustCompile(`<img src="([^"]+)"`)
		ring := body[strings.Index(body, `<span class="ring`):]
		cm, rm := src.FindStringSubmatch(card), src.FindStringSubmatch(ring)
		if cm == nil || rm == nil || cm[1] != rm[1] || !strings.Contains(cm[1], "steamstatic.com") {
			t.Errorf("jogador %d: foto da carta %v diferente da do perfil %v", i, cm, rm)
		}
	}
	for _, id := range []string{fake.ID(6), fake.ID(7)} {
		if body := get(s, "GET", "/player/"+id).Body.String(); strings.Contains(body, "fifa-wrap") {
			t.Errorf("%s não tem nota e mostrou carta", id)
		}
	}
}

func TestFifaNameSize(t *testing.T) {
	for name, want := range map[string]string{"Vi": "", "Alfa Bravo": "", "Charlie Long": "n-md", "Lola Lupinus H": "n-sm", "Lola Lupinus Hayden": "n-xs"} {
		if got := fifaNameSize(name); got != want {
			t.Errorf("fifaNameSize(%q) = %q, queria %q", name, got, want)
		}
	}
}
