package web

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/overwatch"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// mixHub guarda os mixes e devolve o HTML de /mix montado em now.
func mixHub(t *testing.T, list ...mix.Mix) string {
	t.Helper()
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := site(t)
	s.Mixes = ms
	for _, m := range list {
		if err := ms.Add(m); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Update(stats.Build(fake.New(now).Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	w := get(s, "GET", "/mix")
	if w.Code != 200 {
		t.Fatalf("/mix: %d", w.Code)
	}
	body := w.Body.String()
	checkCSP(t, body)
	return body
}

func TestMixHubLobbyEmDestaque(t *testing.T) {
	m := mix.New("quarta braba mirage", now.Add(-time.Hour))
	m.At = now.Add(2 * time.Hour)
	m.Join(mix.Player{Name: "p1", Steam: fake.ID(1), Rating: 60})
	m.Join(mix.Player{Name: "Visitante", TG: 9})
	body := mixHub(t, m)
	for _, want := range []string{`class="card hub-live"`, "quarta braba · Mirage", "<b>2</b>/10 na lista", "faltam 8 pro 5x5", `--p:20%`,
		"Pra entrar, toque em Tô dentro", `href="/mix/` + m.ID + `">Ver o lobby`, "/mix hoje 22h mirage", "Como funciona"} {
		if !strings.Contains(body, want) {
			t.Fatalf("/mix sem %q", want)
		}
	}
	// O prazo do passo 3 sai da constante, não do texto.
	if want := fmt.Sprintf("sai sozinho %d horas depois", int(mix.LateGrace.Hours())); !strings.Contains(body, want) {
		t.Fatalf("/mix sem %q", want)
	}
	if strings.Contains(body, "Nenhum lobby aberto agora") || strings.Contains(body, "Mixes anteriores") {
		t.Fatal("com lobby aberto, nada de estado vazio nem o lobby repetido na lista de baixo")
	}
}

func TestMixHubSemLobby(t *testing.T) {
	// Passou do prazo (a bot ainda não tirou): não fica em destaque.
	late := mix.New("velho", now.Add(-10*time.Hour))
	late.At = now.Add(-mix.LateGrace - time.Minute)
	done := mix.New("final", now.Add(-30*time.Hour))
	done.State, done.Teams = mix.StateDone, []mix.Team{{Name: "Azul"}, {Name: "Vermelho"}}
	done.Games = []mix.Game{{A: 0, B: 1, FromA: -1, FromB: -1, ScoreA: 13, ScoreB: 9, Winner: 0}}
	body := mixHub(t, late, done)
	if strings.Contains(body, "hub-live") || !strings.Contains(body, "Nenhum lobby aberto agora") {
		t.Fatal("sem lobby valendo, o topo mostra o estado vazio")
	}
	if !strings.Contains(body, "Mixes anteriores") || !strings.Contains(body, `href="/mix/`+done.ID+`"`) {
		t.Fatal("o mix encerrado fica na lista de baixo")
	}
}

func TestOverwatchHub(t *testing.T) {
	s, _, cs := owSite(t)
	body := get(s, "GET", "/overwatch").Body.String()
	if !strings.Contains(body, "Nenhum caso em votação agora") || strings.Contains(body, "Encerrados recentes") || !strings.Contains(body, "<code class=\"hub-cmd\">/overwatch</code>") {
		t.Fatal("sem casos: estado vazio compacto e o comando à vista")
	}

	var ids []string
	for i := range owRecent + 2 {
		c, err := cs.Add(overwatch.Case{By: int64(i + 1), Suspect: "suspeito" + string(rune('A'+i))}, bytes.NewReader(demoBytes), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ID)
	}
	if n, err := cs.Sweep(time.Now().Add(overwatch.Window)); err != nil || n != len(ids) {
		t.Fatalf("sweep = %d %v", n, err)
	}
	if _, err := cs.Add(overwatch.Case{By: 99, Suspect: "aberto"}, bytes.NewReader(demoBytes), time.Now()); err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	body = get(s, "GET", "/overwatch").Body.String()
	for _, want := range []string{"Em votação", "Encerrados recentes", "Mais 2 casos encerrados", "<b>aberto</b>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("/overwatch sem %q", want)
		}
	}
	if strings.Contains(body, "Nenhum caso em votação agora") {
		t.Fatal("com caso aberto não tem estado vazio")
	}
}
