package web

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func TestMixPages(t *testing.T) {
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := site(t)
	s.Mixes = ms
	m := mix.New("sexta <b>22h</b> nuke", now)
	for i := 1; i <= 8; i++ {
		m.Join(mix.Player{Name: fmt.Sprint("p", i), Steam: fake.ID(i), Rating: float64(40 + i)})
	}
	m.Join(mix.Player{Name: "<i>Visita</i>"})
	m.Draw(nil, now)
	m.Result(0, 1, 11, 13, "", false, now)
	if err := ms.Add(m); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(stats.Build(fake.New(now).Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	list := get(s, "GET", "/mix")
	if list.Code != 200 || !strings.Contains(list.Body.String(), "/mix/"+m.ID) {
		t.Fatalf("/mix: %d", list.Code)
	}
	w := get(s, "GET", "/mix/"+m.ID)
	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("/mix/id: %d", w.Code)
	}
	for _, want := range []string{"Campeão", "Vermelho", "Nuke", "Reserva", "&lt;i&gt;Visita", "11", "13"} {
		if !strings.Contains(body, want) {
			t.Errorf("página do mix sem %q", want)
		}
	}
	if strings.Contains(body, "<b>22h</b>") || strings.Contains(body, "<i>Visita</i>") {
		t.Error("título ou nome sem escapar")
	}
}
