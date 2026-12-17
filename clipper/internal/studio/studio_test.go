package studio

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/console"
	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
)

type fakeRec struct {
	started time.Time
	stopped bool
}

func (f *fakeRec) Start(out string) (Stopper, error) {
	f.started = time.Now()
	os.WriteFile(out, []byte("cru"), 0o644)
	return f, nil
}
func (f *fakeRec) Stop() error          { f.stopped = true; return nil }
func (f *fakeRec) StartedAt() time.Time { return f.started }

type fakeEnc struct{ skip, length time.Duration }

func (f *fakeEnc) Run(_ context.Context, in, out string, skip, length time.Duration) error {
	f.skip, f.length = skip, length
	return os.WriteFile(out, []byte("mp4"), 0o644)
}

func TestRecord(t *testing.T) {
	var log bytes.Buffer
	dir := t.TempDir()
	g := &Game{CSGODir: dir, LoadWait: time.Millisecond, Connect: func() (console.Console, error) { return &console.Log{W: &log}, nil }}
	rec, enc := &fakeRec{}, &fakeEnc{}
	s := &Studio{Game: g, Rec: rec, Enc: enc, Settle: time.Millisecond, SeekWait: time.Millisecond, Lead: 100 * time.Millisecond, Hide: DefaultHide}

	demo := filepath.Join(dir, "in.dem")
	os.WriteFile(demo, []byte("demo"), 0o644)
	if err := g.Load(context.Background(), demo, "CSGO-abc/../x"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "replays", "bnf", "CSGO-abc_x.dem")); err != nil {
		t.Fatal(err)
	}

	m := highlight.Match{TickRate: 64}
	mo := highlight.Moment{Steam64: "76561198000000001", Name: "Lobo", Title: "Mirage AK-47 3K", StartTick: 6400, EndTick: 6400 + 32,
		Kills: []highlight.Kill{{Tick: 6410}}}
	out := filepath.Join(dir, "clip.mp4")
	if err := s.Record(context.Background(), m, mo, dir, out); err != nil {
		t.Fatal(err)
	}
	if !rec.stopped || enc.length != 500*time.Millisecond {
		t.Fatalf("stop %v length %v", rec.stopped, enc.length)
	}
	if enc.skip < 100*time.Millisecond || enc.skip > 400*time.Millisecond {
		t.Fatalf("skip %v", enc.skip)
	}
	got := log.String()
	for _, want := range []string{"playdemo replays/bnf/CSGO-abc_x", "demo_gototick 6368", "demo_gototick 6400", "cl_draw_only_deathnotices 1", `spec_player "Lobo"`, "demo_resume"} {
		if !strings.Contains(got, want) {
			t.Errorf("faltou %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "demo_resume") < strings.Index(got, "demo_gototick 6400") {
		t.Error("soltou a demo antes de pular para o lance")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "raw-*")); len(left) != 0 {
		t.Errorf("sobrou vídeo cru: %v", left)
	}
}
