package web

import (
	"fmt"
	"os"
	"path/filepath"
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

func TestMixTelegramPhoto(t *testing.T) {
	ms, _ := mix.Open(t.TempDir())
	s := site(t)
	s.Mixes = ms
	s.TGPhotoDir = t.TempDir()
	os.WriteFile(filepath.Join(s.TGPhotoDir, "42.jpg"), []byte("\xff\xd8foto"), 0o600)
	os.WriteFile(filepath.Join(s.TGPhotoDir, "43.jpg"), nil, 0o600)
	m := mix.New("", now)
	m.Join(mix.Player{Name: "Comfoto", TG: 42})
	m.Join(mix.Player{Name: "Semfoto", TG: 43})
	ms.Add(m)
	if err := s.Update(stats.Build(fake.New(now).Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/mix/"+m.ID).Body.String()
	if !strings.Contains(body, `src="/tg/42.jpg?v=`) || strings.Contains(body, "/tg/43.jpg") {
		t.Fatal("foto do Telegram errada na página do mix")
	}
	if w := get(s, "GET", "/tg/42.jpg"); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("/tg/42.jpg: %d", w.Code)
	}
	for _, p := range []string{"/tg/43.jpg", "/tg/..%2fx.jpg", "/tg/42.png", "/tg/99.jpg"} {
		if w := get(s, "GET", p); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}
