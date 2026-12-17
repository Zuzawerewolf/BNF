package video

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArgs(t *testing.T) {
	a := strings.Join(Encode{Caption: "Lobo: 4K 100%"}.Args("in.mkv", "out.mp4", 1500*time.Millisecond, 12*time.Second), " ")
	for _, want := range []string{"-ss 1.500 -i in.mkv -t 12.000", "scale=-2:1080", "fade=t=out:st=11.750", `text='Lobo\: 4K 100\%'`, "+faststart out.mp4"} {
		if !strings.Contains(a, want) {
			t.Errorf("falta %q em %s", want, a)
		}
	}
	v := strings.Join(Encode{Vertical: true, Fade: -1}.Args("i", "o", 0, time.Second), " ")
	if !strings.Contains(v, "crop=ih*9/16:ih,scale=1080:1920") || strings.Contains(v, "fade") {
		t.Errorf("%s", v)
	}
}

// Grava com um "gravador" de mentira (sh que escreve até receber SIGINT) e corta com o ffmpeg
// de verdade, se houver.
func TestRecordAndEncode(t *testing.T) {
	dir := t.TempDir()
	raw := filepath.Join(dir, "raw.mkv")
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("sem ffmpeg")
	}
	r := &Recorder{Cmd: []string{"ffmpeg", "-loglevel", "error", "-y", "-re", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=30",
		"-f", "lavfi", "-i", "sine=f=440", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac", "{out}"}}
	rec, err := r.Start(raw)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond)
	if err := rec.Stop(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "clip.mp4")
	if err := (Encode{Preset: "ultrafast", Height: 360, Caption: "teste"}).Run(context.Background(), raw, out, 500*time.Millisecond, time.Second); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(out); err != nil || st.Size() < 1000 {
		t.Fatalf("%v %v", st, err)
	}
}

func TestFrozenSeesStillAndMovingVideo(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("sem ffmpeg")
	}
	dir := t.TempDir()
	still, moving := filepath.Join(dir, "parado.mp4"), filepath.Join(dir, "andando.mp4")
	for path, src := range map[string]string{still: "color=c=gray:s=320x180:d=6:r=30", moving: "testsrc2=s=320x180:d=6:r=30"} {
		if out, err := exec.Command("ffmpeg", "-loglevel", "error", "-y", "-f", "lavfi", "-i", src, path).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	ctx := context.Background()
	if f, err := Frozen(ctx, "", still, 6*time.Second); err != nil || f < 0.9 {
		t.Fatalf("parado: %.2f %v", f, err)
	}
	if f, err := Frozen(ctx, "", moving, 6*time.Second); err != nil || f > 0.1 {
		t.Fatalf("andando: %.2f %v", f, err)
	}
}
