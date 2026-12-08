package web

import (
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func TestMixLobbyEven(t *testing.T) {
	m := mix.New("hoje 22h", now)
	for i := 1; i <= 3; i++ {
		m.Join(mix.Player{Name: fake.ID(i), Steam: fake.ID(i), Rating: float64(40 + 10*i)})
	}
	m.Join(mix.Player{Name: "convidado", TG: 9, Rating: 55})
	if err := m.Equalize(now); err != nil {
		t.Fatal(err)
	}
	body := lobbyPage(t, m)
	checkCSP(t, body)
	for _, want := range []string{`class="lb-even"`, "Times equilibrados pela Nota do Grupo · diferença de 2,5", "mediana da matilha"} {
		if !strings.Contains(body, want) {
			t.Errorf("lobby equilibrada sem %q", want)
		}
	}
}

func TestMixTimeLabel(t *testing.T) {
	base := time.Date(2026, 12, 7, 12, 0, 0, 0, brt) // segunda
	for at, want := range map[time.Time]string{
		base.Add(9 * time.Hour):   "hoje às 21h",
		base.Add(33 * time.Hour):  "amanhã às 21h",
		base.Add(105 * time.Hour): "sexta (11/12) às 21h",
	} {
		if got := MixTimeLabel(at.UTC(), base.UTC()); got != want {
			t.Errorf("%v: %q, queria %q", at, got, want)
		}
	}
	// No site (now zerado) é sempre a data, nunca "hoje".
	if got := MixTimeLabel(base.Add(9*time.Hour), time.Time{}); got != "segunda (07/12) às 21h" {
		t.Errorf("site: %q", got)
	}
}

func TestMixTimesSection(t *testing.T) {
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := site(t)
	s.Mixes = ms
	v := stats.Build(fake.New(now).Snapshot(now), now)
	slots := stats.MixTimes(v, now)
	if len(slots) == 0 {
		t.Fatal("os dados de exemplo deviam dar algum horário")
	}
	// Quem é provável no primeiro horário entra num mix aberto e aparece destacado.
	open := mix.New("hoje", now)
	first := slots[0].Players[0].P
	open.Join(mix.Player{Name: first.Name, Steam: first.ID})
	ms.Add(open)
	if err := s.Update(v, now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/mix").Body.String()
	checkCSP(t, body)
	if strings.Contains(body, "hoje às") || strings.Contains(body, "amanhã às") {
		t.Error("o site fica em cache: nada de hoje ou amanhã")
	}
	for _, want := range []string{`id="h-times"`, "Sugerir horário pro Mix", "estimativa nossa", `class="in-list"`, "1 já na lista aberta", "<details class=\"mt-how\">"} {
		if !strings.Contains(body, want) {
			t.Errorf("seção de horário sem %q", want)
		}
	}
}
