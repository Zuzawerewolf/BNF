package subs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A capa do clipe é um quadro do meio do vídeo, tirado pelo ffmpeg e guardado ao lado
// dele em subs/<id>.jpg. Sem ela o navegador mostra o primeiro quadro, e o clipe do
// gravador abre saindo do preto: o card ficava todo preto até alguém dar play.

var (
	posterOnce sync.Once
	posterOK   bool
	// posterMu deixa um ffmpeg de capa por vez: a máquina é a mesma do site.
	posterMu sync.Mutex
	posterID = regexp.MustCompile(`^[0-9a-f]{10}$`)
)

// Posters diz se dá para gerar capa aqui (o ffmpeg e o ffprobe estão instalados).
func Posters() bool {
	posterOnce.Do(func() {
		_, e1 := exec.LookPath("ffmpeg")
		_, e2 := exec.LookPath("ffprobe")
		posterOK = e1 == nil && e2 == nil
	})
	return posterOK
}

// Poster é o caminho público da capa, ou vazio sem vídeo guardado ou sem ffmpeg.
func (c Clip) Poster() string {
	if c.File == "" || !Posters() {
		return ""
	}
	return "/m/" + c.ID + ".jpg"
}

func (s *Store) posterPath(id string) string { return filepath.Join(s.dir, "subs", id+".jpg") }

// Poster devolve o arquivo da capa do clipe, gerando na primeira vez.
func (s *Store) Poster(ctx context.Context, id string) (string, error) {
	if !posterID.MatchString(id) || !Posters() {
		return "", ErrNotFound
	}
	c, ok := s.Get(id)
	if !ok || c.File == "" {
		return "", ErrNotFound
	}
	out := s.posterPath(id)
	video := filepath.Join(s.dir, "subs", c.File)
	fresh := func() bool {
		p, err := os.Stat(out)
		if err != nil || p.Size() == 0 {
			return false
		}
		v, err := os.Stat(video)
		return err != nil || !p.ModTime().Before(v.ModTime())
	}
	if fresh() {
		return out, nil
	}
	posterMu.Lock()
	defer posterMu.Unlock()
	if fresh() {
		return out, nil
	}
	if err := makePoster(ctx, video, out); err != nil {
		return "", err
	}
	return out, nil
}

// makePoster tira o quadro a uns 40% do vídeo, quando a ação já começou e antes da
// câmera lenta do fim. O filtro thumbnail escolhe, entre os quadros seguintes, o mais
// parecido com a média, que foge do quadro borrado de um movimento rápido.
func makePoster(ctx context.Context, video, out string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	at := 0.0
	if d, err := duration(ctx, video); err == nil && d > 0 {
		at = d * 0.4
	}
	tmp := fmt.Sprintf("%s.%s.tmp.jpg", strings.TrimSuffix(out, ".jpg"), newID())
	defer os.Remove(tmp)
	try := func(at float64) error {
		cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
			"-ss", strconv.FormatFloat(at, 'f', 2, 64), "-i", video,
			"-vf", "thumbnail=24,scale='min(960,iw)':-2", "-frames:v", "1", "-q:v", "4", tmp)
		if msg, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(msg)))
		}
		if st, err := os.Stat(tmp); err != nil || st.Size() == 0 {
			return errors.New("ffmpeg não tirou o quadro")
		}
		return nil
	}
	err := try(at)
	if err != nil && at > 0 {
		err = try(0)
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, out)
}

func duration(ctx context.Context, video string) (float64, error) {
	raw, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", video).Output()
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
}

// WarmPosters gera as capas que faltam, do clipe mais novo para o mais velho.
func (s *Store) WarmPosters(ctx context.Context) (made int) {
	if !Posters() {
		return 0
	}
	for _, c := range s.List() {
		if ctx.Err() != nil {
			return made
		}
		if c.File == "" {
			continue
		}
		if _, err := os.Stat(s.posterPath(c.ID)); err == nil {
			continue
		}
		if _, err := s.Poster(ctx, c.ID); err == nil {
			made++
		}
	}
	return made
}
