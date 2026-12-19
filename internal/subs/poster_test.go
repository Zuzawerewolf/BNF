package subs

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPoster grava um vídeo que abre do preto e confere que a capa sai do meio dele, não preta.
func TestPoster(t *testing.T) {
	if !Posters() {
		t.Skip("sem ffmpeg")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mp4")
	// 4 s de barras coloridas com fade do preto no começo, como o clipe do gravador.
	if out, err := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=30:duration=4",
		"-vf", "fade=in:0:15", "-pix_fmt", "yuv420p", "-c:v", "libx264", src).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(src)
	c, err := s.Add(Clip{Title: "Ace", Source: SourceBNF}, bytes.NewReader(raw), 0, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if c.Poster() != "/m/"+c.ID+".jpg?v="+posterVersion {
		t.Fatalf("caminho da capa: %q", c.Poster())
	}
	path, err := s.Poster(context.Background(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	img, _ := os.ReadFile(path)
	if len(img) < 2000 || !bytes.HasPrefix(img, []byte{0xff, 0xd8}) {
		t.Fatalf("capa estranha: %d bytes", len(img))
	}
	// O quadro preto do fade vira um JPEG minúsculo; o do meio tem as barras.
	if _, err := s.Poster(context.Background(), "../../etc"); err == nil {
		t.Fatal("aceitou id inválido")
	}
	if n := s.WarmPosters(context.Background()); n != 0 {
		t.Fatalf("refez capa que já existia: %d", n)
	}
	// A miniatura do Telegram é a capa em até 320 px.
	thumb, err := s.Thumb(context.Background(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=width", "-of", "csv=p=0", thumb).Output(); err != nil || strings.TrimSpace(string(out)) != "320" {
		t.Fatalf("miniatura: %q %v", out, err)
	}
	if err := s.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a capa ficou depois de apagar o clipe")
	}
	if _, err := os.Stat(thumb); !os.IsNotExist(err) {
		t.Fatal("a miniatura ficou depois de apagar o clipe")
	}
}
