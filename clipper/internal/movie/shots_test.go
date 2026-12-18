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
	// Uma tomada só, rolando direto da abertura até depois da última kill, sem câmera lenta
	// nem troca de câmera: nada de emenda pulando para o hino.
	if len(shots) != 1 || shots[0].Start != 9808 || shots[0].End != 10428 || shots[0].Slow > 1 || len(shots[0].Cams) != 0 {
		t.Fatalf("%+v", shots)
	}
}

func TestDirectCloseUpOnGrenadeAndKnife(t *testing.T) {
	m, mo := cineMatch()
	mo.Kills = []highlight.Kill{{Tick: 9950, Weapon: "HE Grenade"}, {Tick: 10300, Weapon: "Knife"}}
	shots := Direct(m, mo, true)
	// A granada: terceira pessoa de 0,75 s antes (48 ticks) até 0,75 s depois, e volta.
	a := shots[0].Cams
	// e a faca, a última kill, do mesmo jeito, na mesma tomada.
	if len(shots) != 1 || len(a) != 8 || a[0] != (Action{9950 - 48, "spec_mode 3"}) || a[2] != (Action{9950 + 48, "spec_mode 1"}) ||
		a[4] != (Action{10300 - 48, "spec_mode 3"}) || a[6] != (Action{10300 + 48, "spec_mode 1"}) {
		t.Fatalf("granada e faca: %+v", shots)
	}
	seqs := Actions([]Take{{Name: "a", Slot: 7, Shots: shots}}, 60, 64, nil)
	if !has(seqs[0].Actions, "spec_player 7") || has(seqs[0].Actions, "spec_player {slot}") {
		t.Fatal("slot não trocado")
	}
	if closeUp(highlight.Kill{Weapon: "AK-47"}) || !closeUp(highlight.Kill{Weapon: "Molotov"}) || !closeUp(highlight.Kill{Weapon: "Karambit"}) {
		t.Fatal("closeUp")
	}
}

func TestDirectNoSlowMo(t *testing.T) {
	m, mo := cineMatch()
	mo.Kills = []highlight.Kill{{Tick: 9900}, {Tick: 10050, NoScope: true}, {Tick: 10300}}
	mo.Parts = []highlight.Part{{StartTick: 9700, EndTick: 10428}}
	// Nem o noscope do meio parte a tomada: o lance rola inteiro na velocidade do jogo.
	if shots := Direct(m, mo, true); len(shots) != 1 || shots[0].Start != 9700 || shots[0].End != 10428 || shots[0].Slow > 1 {
		t.Fatalf("%+v", shots)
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
