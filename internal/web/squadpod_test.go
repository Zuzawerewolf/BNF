package web

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// squadSite tem quatro partidas de Premier com três da matilha (1, 2 e 4). Cada um ganha
// +100, +200 e +50 pontos depois da partida base, a mais antiga.
func squadSite(t *testing.T) *Site {
	t.Helper()
	w := fake.New(now)
	team := []int{1, 2, 4}
	kills := map[int]int{1: 20, 2: 18, 4: 15}
	ranks := map[string]float64{"sq-0": 10000, "sq-1": 10100, "sq-2": 10300, "sq-3": 10350}
	for i, id := range []string{"sq-0", "sq-1", "sq-2", "sq-3"} {
		w.AddGame(now, fake.Game{ID: id, Map: "de_mirage", Source: "matchmaking", Ago: time.Duration(200-50*i) * time.Hour,
			Mine: 13, Them: 7, Team: team, Kills: kills})
	}
	snap := w.Snapshot(now)
	for _, n := range team {
		for i := range snap.Entries[fake.ID(n)].Profile.RecentMatches {
			m := &snap.Entries[fake.ID(n)].Profile.RecentMatches[i]
			if r, ok := ranks[m.ID]; ok {
				m.Rank = &r
			}
		}
	}
	s := site(t)
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestHomePodiumSquadMatches(t *testing.T) {
	body := get(squadSite(t), "GET", "/").Body.String()
	for _, want := range []string{
		`type="radio" name="podio" id="podio-nota" class="podsw-in" checked`,
		`type="radio" name="podio" id="podio-best" class="podsw-in"`,
		`type="radio" name="podio" id="podio-squad" class="podsw-in"`,
		`<label for="podio-nota">Nota do Grupo</label>`,
		`<label for="podio-best">Melhores individualmente</label>`,
		`<label for="podio-squad">Melhores partidas</label>`,
		`class="podsw-panel podsw-squad"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("home sem %q", want)
		}
	}
	i := strings.Index(body, `class="podsw-panel podsw-squad"`)
	squad := body[i:]
	squad = squad[:strings.Index(squad, `podsw-note`)]
	if n := strings.Count(squad, `class="card pod pod-sq pod-best`); n != 3 {
		t.Fatalf("%d cartões, queria 3", n)
	}
	// ordem pelo ganho médio: +200, +100, +50
	a, b, c := strings.Index(squad, "/partida/sq-2"), strings.Index(squad, "/partida/sq-1"), strings.Index(squad, "/partida/sq-3")
	if a < 0 || a > b || b > c {
		t.Errorf("ordem das partidas: %d %d %d", a, b, c)
	}
	for _, want := range []string{"&#43;200 pts", "&#43;100 pts", "&#43;50 pts", "em média, no Premier", "conta nossa", "13–7",
		`href="/player/` + fake.ID(1) + `"`, `href="/player/` + fake.ID(2) + `"`, `href="/player/` + fake.ID(4) + `"`, "3 da matilha"} {
		if !strings.Contains(squad, want) {
			t.Errorf("pódio das partidas sem %q", want)
		}
	}
	// brilho só no 1º de cada um dos três pódios
	if n := strings.Count(body, `class="pod-glint"`); n != 3 {
		t.Errorf("%d brilhos, queria 3", n)
	}
	// o pódio individual segue com três cartões próprios
	if n := strings.Count(body, `class="card pod pod-best`); n != 3 {
		t.Errorf("%d cartões individuais, queria 3", n)
	}
}

func TestHomeSquadNeedsThreeMatches(t *testing.T) {
	body := get(site(t), "GET", "/").Body.String() // dados falsos sem trio de Premier
	if strings.Contains(body, "podio-squad") || strings.Contains(body, "podsw-squad") {
		t.Error("sem três partidas da matilha com ganho de Premier, o pódio não aparece")
	}
	if !strings.Contains(body, `<label for="podio-best">Melhores individualmente</label>`) {
		t.Error("a chave de dois pódios tem que continuar")
	}
}

func TestNavLabelAndMolodoyButtons(t *testing.T) {
	body := get(site(t), "GET", "/").Body.String()
	if !strings.Contains(body, `<a href="/nota" ><svg aria-hidden="true"><use href="#i-nota"/></svg>A nota</a>`) {
		t.Error("o menu devia chamar a opção de A nota")
	}
	for _, old := range []string{"Como funciona a nota", "Como a nota funciona", "nav-short", "nav-long"} {
		if strings.Contains(body, old) {
			t.Errorf("sobrou %q", old)
		}
	}
	for _, want := range []string{
		`popovertarget="molodoy-sim">Lógico que é Molodoy porra</button>`,
		`popovertarget="molodoy-nao">Não é Molodoy</button>`,
		`id="molodoy-sim" popover`, `id="molodoy-nao" popover`,
		`src="/s/memes/molodoy-cabelo.`, `src="/s/memes/fallen-meme.`, `alt="Molodoy`, `alt="Meme do FalleN`,
		`popovertargetaction="hide"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rodapé sem %q", want)
		}
	}
	// as imagens são servidas com hash no nome
	i := strings.Index(body, `src="/s/memes/fallen-meme.`)
	url := body[i+5 : i+5+strings.Index(body[i+5:], `"`)]
	if r := get(site(t), "GET", url); r.Code != 200 || r.Header().Get("Content-Type") != "image/webp" || !strings.Contains(r.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("imagem %s: %d %s %s", url, r.Code, r.Header().Get("Content-Type"), r.Header().Get("Cache-Control"))
	}
}

// A partida de cheater no meio sai da conta, mas o ganho da seguinte é medido contra ela:
// sq-3 vale +50 (10350 depois de 10300), não +250 (contra a sq-1).
func TestSquadGainIgnoresCheaterGap(t *testing.T) {
	w := fake.New(now)
	team := []int{1, 2, 4}
	kills := map[int]int{1: 20, 2: 18, 4: 15}
	ranks := map[string]float64{"sq-0": 10000, "sq-1": 10100, "sq-2": 10300, "sq-3": 10350}
	for i, id := range []string{"sq-0", "sq-1", "sq-2", "sq-3"} {
		w.AddGame(now, fake.Game{ID: id, Map: "de_mirage", Source: "matchmaking", Ago: time.Duration(200-50*i) * time.Hour,
			Mine: 13, Them: 7, Team: team, Kills: kills})
	}
	snap := w.Snapshot(now)
	for _, n := range team {
		rm := snap.Entries[fake.ID(n)].Profile.RecentMatches
		for i := range rm {
			if r, ok := ranks[rm[i].ID]; ok {
				rm[i].Rank = &r
			}
		}
	}
	snap.Cheaters = map[string]store.Mark{"sq-2": {By: "Alfa", At: now}}
	v := stats.Build(snap, now)
	got := v.SquadMatches(5)
	for _, m := range got {
		if m.MatchID == "sq-2" {
			t.Fatal("a partida de cheater não entra no pódio")
		}
		if m.MatchID == "sq-3" && m.Gain != 50 {
			t.Fatalf("sq-3 ganhou %.0f, queria +50", m.Gain)
		}
	}
	if len(got) != 2 {
		t.Fatalf("queria sq-1 e sq-3: %+v", got)
	}
}

// O Leetify Rating reconstruído já é uma média móvel: sem média do período, sem média móvel
// e sem "Média" nos resumos, só o valor atual, os extremos e a variação.
func TestLeetifyRatingPanelIsRolling(t *testing.T) {
	w := fake.New(now)
	for i := range 20 {
		w.AddGame(now, fake.Game{ID: fmt.Sprintf("roll-%d", i), Map: "de_mirage", Source: "matchmaking",
			Ago: time.Duration(300-10*i) * time.Hour, Mine: 13, Them: 7, Team: []int{1}, Kills: map[int]int{1: 15 + i}})
	}
	s := site(t)
	if err := s.Update(stats.Build(w.Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/player/"+fake.ID(1)).Body.String()
	i := strings.Index(body, `data-panel="leetify" data-rolling`)
	if i < 0 {
		t.Fatal("painel do Leetify Rating sem data-rolling")
	}
	panel := body[i:]
	panel = panel[:strings.Index(panel, `data-panel="rating"`)]
	if strings.Contains(panel, "data-ma=") || !strings.Contains(panel, `class="ix-avg off"`) || !strings.Contains(panel, `data-rolling`) {
		t.Error("o gráfico não pode ter média móvel nem média do período")
	}
	for _, bad := range []string{"<dt>Média</dt>", "Últimas 5 vs. 5 antes"} {
		if strings.Contains(panel, bad) {
			t.Errorf("resumo do Leetify Rating não pode ter %q", bad)
		}
	}
	for _, want := range []string{"<dt>Atual</dt>", "<dt>Melhor</dt>", "<dt>Variação no período</dt>"} {
		if !strings.Contains(panel, want) {
			t.Errorf("resumo sem %q", want)
		}
	}
	if !strings.Contains(body[strings.Index(body, `data-panel="rating"`):], "<dt>Média</dt>") {
		t.Error("a variação por partida continua com média")
	}
}
