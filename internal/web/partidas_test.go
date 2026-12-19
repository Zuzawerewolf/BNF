package web

import (
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func TestPartidasPage(t *testing.T) {
	s := site(t)
	v := s.view.Load()
	if len(v.Feed) < 2 {
		t.Fatalf("o fake tem %d partidas", len(v.Feed))
	}
	// A partida mais nova foi lida pelo gravador: ganha o link dos lances.
	it := v.Feed[0]
	var pack []string
	for _, p := range it.Players {
		pack = append(pack, p.ID)
	}
	const code = "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2"
	s.Board = clipper.OpenBoard(t.TempDir())
	s.Board.SetCatalog(clipper.Catalog{Match: code, Code: code, Map: it.Map, Players: 10, Pack: pack, PlayedAt: it.At,
		Moments: []clipper.Moment{{Key: code + ":" + pack[0] + ":r3:100", Steam64: pack[0], Round: 3, Title: "AK-47 3K", Score: 6}}}, now)
	if err := s.Update(stats.Build(fake.New(now).Snapshot(now), now), now); err != nil {
		t.Fatal(err)
	}
	w := get(s, "GET", "/partidas")
	page := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	for _, want := range []string{"Partidas da matilha", "data-pfilter", `<option value="matchmaking">Premier</option>`,
		`href="/lances#l-` + code + `"`, `href="/partidas" aria-current="page"`, `data-p="` + strings.Join(pack, " ") + `"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("faltou %q na página", want)
		}
	}
	if n := strings.Count(page, `<li class="card match"`); n != len(s.partidasData(v).Rows) || n < 2 {
		t.Fatalf("%d partidas na página", n)
	}
	// O menu leva à página de todo lugar; os lances têm a âncora que a partida usa.
	if !strings.Contains(get(s, "GET", "/").Body.String(), `href="/partidas"`) {
		t.Fatal("sem link no menu")
	}
	if !strings.Contains(get(s, "GET", "/lances").Body.String(), `id="l-`+code+`"`) {
		t.Fatal("sem âncora no /lances")
	}
}
