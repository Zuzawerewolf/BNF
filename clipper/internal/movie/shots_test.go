package movie

import (
	"strings"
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
	// Tudo na tela de quem fez: nenhuma troca de câmera, nem na abertura nem no fim.
	for _, sh := range shots {
		if len(sh.Cams) != 0 {
			t.Fatalf("câmera fora da tela da pessoa: %+v", sh)
		}
	}
}

func TestDirectCloseUpOnGrenadeAndKnife(t *testing.T) {
	m, mo := cineMatch()
	mo.Kills = []highlight.Kill{{Tick: 9950, Weapon: "HE Grenade"}, {Tick: 10300, Weapon: "Knife"}}
	shots := Direct(m, mo, true)
	// A granada: terceira pessoa de 0,75 s antes (48 ticks) até 0,75 s depois, e volta.
	a := shots[0].Cams
	// (a faca, 0,75 s antes da lenta, já começa nesta tomada: a terceira pessoa entra em 10252)
	if len(a) != 6 || a[0] != (Action{9950 - 48, "spec_mode 3"}) || a[2] != (Action{9950 + 48, "spec_mode 1"}) || a[4] != (Action{10300 - 48, "spec_mode 3"}) {
		t.Fatalf("granada: %+v", a)
	}
	// A faca é a última kill, na lenta: a lenta inteira e o resto ficam em terceira pessoa até
	// 0,75 s depois dela.
	var modes []string
	for _, sh := range shots[1:] {
		for _, c := range sh.Cams {
			if strings.HasPrefix(c.Cmd, "spec_mode") {
				modes = append(modes, c.Cmd)
			}
		}
	}
	if len(modes) == 0 || modes[0] != "spec_mode 3" || modes[len(modes)-1] != "spec_mode 1" {
		t.Fatalf("faca: %+v", shots[1:])
	}
	seqs := Actions([]Take{{Name: "a", Slot: 7, Shots: shots}}, 60, 64, nil)
	if !has(seqs[0].Actions, "spec_player 7") || has(seqs[0].Actions, "spec_player {slot}") {
		t.Fatal("slot não trocado")
	}
	if closeUp(highlight.Kill{Weapon: "AK-47"}) || !closeUp(highlight.Kill{Weapon: "Molotov"}) || !closeUp(highlight.Kill{Weapon: "Karambit"}) {
		t.Fatal("closeUp")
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
	if shots[0].Start != 9700 || shots[len(shots)-1].End != 10428 || has(shots[len(shots)-1].Cams, "spec_mode 3") {
		t.Fatalf("pontas: %+v", shots)
	}
}

func TestActionsOneModeAtStart(t *testing.T) {
	sh := Shot{Start: 5000, End: 5300, Cams: append(chase(5000), Action{5128, "spec_mode 1"}, Action{5128, "spec_player {slot}"})}
	seq := Actions([]Take{{Name: "a", Slot: 8, Shots: []Shot{sh}}}, 120, 64, nil)[0]
	var atStart, before []string
	for _, a := range seq.Actions {
		switch {
		case a.Tick == 5000:
			atStart = append(atStart, a.Cmd)
		case a.Tick == 5000-8:
			before = append(before, a.Cmd)
		}
	}
	if strings.Join(atStart, "|") != "spec_mode 3|spec_player 8|startmovie a_p00_ jpg wav" {
		t.Fatalf("começo: %v", atStart)
	}
	if strings.Join(before, "|") != "spec_mode 3|spec_player 8" {
		t.Fatalf("antes de gravar: %v", before)
	}
	if !has(seq.Actions, "spec_mode 1") {
		t.Fatal("a troca para a primeira pessoa no meio sumiu")
	}
}

func TestChaseWindows(t *testing.T) {
	// Abre em terceira pessoa por 2 s (128 ticks) e passa para a primeira.
	sh := Shot{Start: 1000, End: 1640, Cams: append(chase(1000), Action{1128, "spec_mode 1"})}
	if got := enableExpr(chaseWindows(sh, 64)); got != "between(t,0.0000,2.0000)" {
		t.Fatalf("abertura: %s", got)
	}
	// Lenta em primeira pessoa: sem HUD inteira.
	if got := enableExpr(chaseWindows(Shot{Start: 1000, End: 1064, Slow: 2}, 64)); got != "0" {
		t.Fatalf("lenta: %s", got)
	}
	// Fim em terceira pessoa até o fim da tomada.
	end := Shot{Start: 2000, End: 2320, Cams: chase(2000)}
	if w := chaseWindows(end, 64); len(w) != 1 || w[0][0] != 0 || w[0][1] < 5 {
		t.Fatalf("fim: %v", w)
	}
}

func TestResidentKeepsGameOpen(t *testing.T) {
	seqs := Resident(Actions([]Take{{Name: "a", Slot: 3, Shots: []Shot{{Start: 1000, End: 1300}, {Start: 5000, End: 5300}}}}, 120, 64, nil))
	var ends int
	for _, s := range seqs {
		for _, a := range s.Actions {
			if a.Cmd == "quit" {
				t.Fatalf("quit no roteiro do jogo aberto: %+v", a)
			}
			if a.Cmd == EndMark {
				ends++
			}
		}
	}
	if ends != 1 {
		t.Fatalf("o fim tem que ser marcado uma vez, veio %d", ends)
	}
}
