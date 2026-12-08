package web

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// lobbyPage guarda o mix e devolve o HTML de /mix/<id>.
func lobbyPage(t *testing.T, m mix.Mix) string {
	t.Helper()
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := site(t)
	s.Mixes = ms
	if err := ms.Add(m); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(stats.Build(fake.New(now).Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	w := get(s, "GET", "/mix/"+m.ID)
	if w.Code != 200 {
		t.Fatalf("/mix/%s: %d", m.ID, w.Code)
	}
	if l := get(s, "GET", "/mix"); l.Code != 200 {
		t.Fatalf("/mix: %d", l.Code)
	}
	return w.Body.String()
}

var inlineStyle = regexp.MustCompile(`style="([^"]*)"`)

// checkCSP: nada de script inline nem data:, e style só com as variáveis que o site já usa.
func checkCSP(t *testing.T, body string) {
	t.Helper()
	if strings.Contains(body, "data:") || regexp.MustCompile(`<script>|<script [^>]*>[^<]`).MatchString(body) {
		t.Fatal("página com script inline ou data:")
	}
	for _, m := range inlineStyle.FindAllStringSubmatch(body, -1) {
		if !regexp.MustCompile(`^--[a-z]+:[0-9.%]+$`).MatchString(m[1]) {
			t.Fatalf("style inline fora do padrão: %q", m[1])
		}
	}
}

func TestMixLobbyOpen(t *testing.T) {
	m := mix.New("2x2 hoje 22h", now)
	m.Join(mix.Player{Name: "p1", Steam: fake.ID(1), Rating: 60})
	m.Join(mix.Player{Name: `<script>alert(1)</script>`, TG: 7})
	m.Join(mix.Player{Name: "p3", Steam: fake.ID(3), Rating: 50})
	body := lobbyPage(t, m)
	for _, want := range []string{`class="mix-lobby card`, "Lado A", "Lado B", "vaga aberta", `<b>1</b> vaga aberta`, `aria-current="step"`, "&lt;script&gt;alert(1)&lt;/script&gt;", "Mapa a definir"} {
		if !strings.Contains(body, want) {
			t.Errorf("lobby aberta sem %q", want)
		}
	}
	if strings.Contains(body, "<script>alert") {
		t.Fatal("nome sem escapar")
	}
	if strings.Count(body, `class="lb-slot empty"`) != 1 {
		t.Fatalf("vagas vazias: %d", strings.Count(body, `class="lb-slot empty"`))
	}
	checkCSP(t, body)

	m.Cancel()
	if body := lobbyPage(t, m); !strings.Contains(body, "Mix cancelado") || !strings.Contains(body, "is-canceled") {
		t.Fatal("mix cancelado sem aviso na lobby")
	}
}

func TestMixLobbyVeto(t *testing.T) {
	m := mix.New("", now)
	for i := 1; i <= 4; i++ {
		m.Join(mix.Player{Name: fmt.Sprint("p", i), Steam: fake.ID(i), TG: int64(i), Rating: float64(40 + i)})
	}
	m.Draw(nil, now)
	m.Teams[0].Players[0].Name = `<img src=x onerror=alert(1)>`
	turn := m.Veto.Turn()
	if err := m.BanMap(m.Teams[turn].Players[0].TG, "", "de_nuke", false); err != nil {
		t.Fatal(err)
	}
	body := lobbyPage(t, m)
	for _, want := range []string{"Veto de mapas", "<s>Nuke</s>", "1º ban", "vez de banir", "Mapa no veto", "capitão", "no páreo", "1 de 8 bans", "o último ban é do", `class="tag st-veto">veto<`} {
		if !strings.Contains(body, want) {
			t.Errorf("veto em andamento sem %q", want)
		}
	}
	if strings.Contains(body, "<img src=x") {
		t.Fatal("nome do capitão sem escapar")
	}
	if strings.Contains(body, `class="tag st-closed"`) {
		t.Fatal("etiqueta do topo diz em jogo durante o veto")
	}
	checkCSP(t, body)

	for !m.Veto.Done() {
		m.BanMap(m.Teams[m.Veto.Turn()].Players[0].TG, "", m.Veto.Left()[0], false)
	}
	m.Result(0, 1, 9, 13, "", false, now)
	body = lobbyPage(t, m)
	for _, want := range []string{"mapa do mix", "acabou: sobrou Train", `class="vm final"`, `<span>9</span>`, `<span>13</span>`, "venceu o Vermelho", "Campeão"} {
		if !strings.Contains(body, want) {
			t.Errorf("veto fechado sem %q", want)
		}
	}
	if strings.Count(body, "<s>") != len(mix.VetoPool)-1 {
		t.Fatalf("banidos riscados: %d", strings.Count(body, "<s>"))
	}
	if strings.Contains(body, `id="h-chave"`) {
		t.Fatal("jogo de dois times repete o placar na chave")
	}
	checkCSP(t, body)
}

func TestMixLobbyDraftAndBracket(t *testing.T) {
	m := mix.New("2x2", now)
	for i := 1; i <= 4; i++ {
		m.Join(mix.Player{Name: fmt.Sprint("p", i), Steam: fake.ID(i), TG: int64(i), Rating: float64(40 + i)})
	}
	m.StartDraft(now)
	body := lobbyPage(t, m)
	for _, want := range []string{"Falta escolher", "escolhendo", `class="tag st-times">times<`, "vaga aberta"} {
		if !strings.Contains(body, want) {
			t.Errorf("draft sem %q", want)
		}
	}
	n := mix.New("", now)
	for i := 1; i <= 15; i++ {
		n.Join(mix.Player{Name: fmt.Sprint("q", i), Rating: float64(i)})
	}
	n.Draw(nil, now)
	body = lobbyPage(t, n)
	if !strings.Contains(body, `lb-board multi`) || !strings.Contains(body, `id="h-chave"`) || strings.Contains(body, `id="h-veto"`) {
		t.Fatal("mix de 3 times: lobby, chave e sem veto")
	}
	checkCSP(t, body)
}

func TestMixLobbyProxyBan(t *testing.T) {
	m := mix.New("", now)
	m.By = 50
	m.Join(mix.Player{Name: "g1", Rating: 90})
	m.Join(mix.Player{Name: "a", TG: 1, Rating: 80})
	m.Join(mix.Player{Name: "b", TG: 2, Rating: 70})
	m.Join(mix.Player{Name: "g2", Rating: 60})
	m.Draw(nil, now)
	if err := m.BanMap(99, "<b>Admin</b>", "de_nuke", true); err != nil {
		t.Fatal(err)
	}
	body := lobbyPage(t, m)
	if !strings.Contains(body, "(por &lt;b&gt;Admin&lt;/b&gt;)") {
		t.Fatal("ban no lugar do time sem o (por quem)")
	}
}
