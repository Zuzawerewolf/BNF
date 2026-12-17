package movie

import (
	"testing"

	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
)

func cineMatch() (highlight.Match, highlight.Moment) {
	const me = "1"
	var track []highlight.Sample
	for t := 0; t < 20000; t += 8 {
		track = append(track, highlight.Sample{Tick: t, Pos: highlight.Vec{X: float64(t), Y: 0, Z: 0}, Alive: true})
	}
	m := highlight.Match{TickRate: 64, Tracks: map[string][]highlight.Sample{me: track}}
	mo := highlight.Moment{Steam64: me,
		Kills: []highlight.Kill{{Tick: 10000}, {Tick: 10300}},
		Parts: []highlight.Part{{StartTick: 10000 - 192, EndTick: 10300 + 128}}}
	return m, mo
}

func TestDirectPOVKeepsParts(t *testing.T) {
	m, mo := cineMatch()
	shots := Direct(m, mo, false)
	if len(shots) != 1 || shots[0].Start != 9808 || shots[0].End != 10428 || len(shots[0].Cams) != 0 {
		t.Fatalf("%+v", shots)
	}
}

func TestDirectCine(t *testing.T) {
	m, mo := cineMatch()
	shots := Direct(m, mo, true)
	// Antes da lenta, a lenta (0,5 s antes e depois da última kill) e o fim em terceira pessoa.
	if len(shots) != 3 {
		t.Fatalf("%d tomadas: %+v", len(shots), shots)
	}
	a, slow, end := shots[0], shots[1], shots[2]
	if a.Start != 9808 || a.End != 10300-32 || slow.Start != 10268 || slow.End != 10332 || slow.Slow != 2 || end.Start != 10332 || end.End != 10428 {
		t.Fatalf("cortes: %+v %+v %+v", a, slow, end)
	}
	if !has(end.Cams, "spec_mode 3") {
		t.Fatalf("fim sem terceira pessoa: %+v", end.Cams)
	}
	// Com 1,2 s antes da primeira kill não cabe a abertura (precisa de 1 s e acabar 0,8 s antes).
	mo.Parts[0].StartTick = 10000 - 77
	if c := Direct(m, mo, true)[0].Cams; has(c, "spec_mode 3") {
		t.Fatalf("abertura sem tempo: %+v", c)
	}
}

func TestDirectCineIntro(t *testing.T) {
	m, mo := cineMatch()
	mo.Parts[0].StartTick = 10000 - 64*3 - 64 // 4 s antes: dá 2 s de abertura
	shots := Direct(m, mo, true)
	c := shots[0].Cams
	if len(c) != 4 || c[0] != (Action{shots[0].Start, "spec_mode 3"}) || c[2] != (Action{shots[0].Start + 128, "spec_mode 1"}) {
		t.Fatalf("abertura: %+v", c)
	}
	seqs := Actions([]Take{{Name: "a", Slot: 7, Shots: shots}}, 60, 64, nil)
	if !has(seqs[0].Actions, "spec_player 7") || has(seqs[0].Actions, "spec_player {slot}") {
		t.Fatal("slot não trocado")
	}
}

func TestDirectSlowsSpecialKills(t *testing.T) {
	m, mo := cineMatch()
	mo.Kills = []highlight.Kill{{Tick: 9900}, {Tick: 10050, NoScope: true}, {Tick: 10300}}
	mo.Parts = []highlight.Part{{StartTick: 9700, EndTick: 10428}}
	shots := Direct(m, mo, true)
	var slow []int
	for _, sh := range shots {
		if sh.Slow > 1 {
			slow = append(slow, sh.Start)
		}
	}
	// Lenta no noscope do meio e na última kill; a primeira, comum, passa normal.
	if len(slow) != 2 || slow[0] != 10050-32 || slow[1] != 10300-32 {
		t.Fatalf("lentas em %v: %+v", slow, shots)
	}
	// Tomadas emendadas, sem buraco nem sobra.
	for i := 1; i < len(shots); i++ {
		if shots[i].Start != shots[i-1].End {
			t.Fatalf("buraco entre %+v e %+v", shots[i-1], shots[i])
		}
	}
	if shots[0].Start != 9700 || shots[len(shots)-1].End != 10428 || !has(shots[len(shots)-1].Cams, "spec_mode 3") {
		t.Fatalf("pontas: %+v", shots)
	}
}
