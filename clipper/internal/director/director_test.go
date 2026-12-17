package director

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
)

const me = "76561198000000001"

func match() (highlight.Match, highlight.Moment) {
	var track []highlight.Sample
	for t := 1000; t <= 3000; t += 8 {
		track = append(track, highlight.Sample{Tick: t, Pos: highlight.Vec{X: float64(t - 1000), Y: 0, Z: 0}, Yaw: 0, Alive: true})
	}
	m := highlight.Match{TickRate: 64, Tracks: map[string][]highlight.Sample{me: track}}
	mo := highlight.Moment{Steam64: me, Name: "Lobo", StartTick: 1000, EndTick: 1000 + 64*10,
		Kills: []highlight.Kill{{Tick: 1000 + 64*5}, {Tick: 1000 + 64*7}}}
	return m, mo
}

func TestPOV(t *testing.T) {
	m, mo := match()
	s := Plan(m, mo, Commands{}, Options{Style: "pov"})
	if s.Length != 10*time.Second || s.StartTick != 1000 {
		t.Fatalf("%v %d", s.Length, s.StartTick)
	}
	joined := strings.Join(s.Setup, "\n")
	if !strings.Contains(joined, `spec_player "Lobo"`) || !strings.Contains(joined, "spec_mode 2") {
		t.Fatalf("%q", joined)
	}
}

func TestCine(t *testing.T) {
	m, mo := match()
	s := Plan(m, mo, Commands{}, Options{Style: "cine"})
	// 0,8 s de jogo a 0,4x viram 2 s: o clipe passa de 10 para 11,2 s.
	if math.Abs(s.Length.Seconds()-11.2) > 0.05 {
		t.Fatalf("duração %v", s.Length)
	}
	var gotos, slow int
	for i, c := range s.Cues {
		if i > 0 && c.At < s.Cues[i-1].At {
			t.Fatal("roteiro fora de ordem")
		}
		for _, cmd := range c.Cmds {
			if strings.HasPrefix(cmd, "spec_goto ") {
				gotos++
			}
			if cmd == "demo_timescale 0.40" {
				slow++
				// a última kill é no segundo 7: a câmera lenta começa 0,4 s antes.
				if math.Abs(c.At.Seconds()-6.6) > 0.05 {
					t.Fatalf("câmera lenta em %v", c.At)
				}
			}
		}
	}
	if gotos < 60 || slow != 1 {
		t.Fatalf("gotos %d slow %d", gotos, slow)
	}
}

func TestLookAt(t *testing.T) {
	yaw, pitch := lookAt(highlight.Vec{}, highlight.Vec{X: 0, Y: 10, Z: -10})
	if math.Abs(yaw-90) > 1e-9 || math.Abs(pitch-45) > 1e-9 {
		t.Fatalf("%v %v", yaw, pitch)
	}
}

func TestFollowIsSmooth(t *testing.T) {
	m, _ := match()
	tr := m.Tracks[me]
	if p := follow(tr, 1504); math.Abs(p.X-504) > 1e-6 {
		t.Fatalf("%v", p)
	}
	if p := follow(tr, 99999); p.X != 2000 {
		t.Fatalf("%v", p)
	}
}

func TestUnsafeNameDoesNotReachConsole(t *testing.T) {
	m, mo := match()
	for _, bad := range []string{`x"; quit; "`, "a;b", "tab\there"} {
		mo.Name = bad
		m.Names = map[string]string{mo.Steam64: bad}
		s := Plan(m, mo, Commands{}, Options{Style: "pov"})
		for _, c := range append(s.Setup, s.Cues[0].Cmds...) {
			if strings.Contains(c, "spec_player") || strings.Contains(c, "quit") {
				t.Fatalf("nome %q virou comando %q", bad, c)
			}
		}
	}
}
