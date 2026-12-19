package subs

import (
	"context"
	_ "embed"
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
// dele em subs/<id>.capa.jpg, com o logo da BNF. Sem ela o navegador mostra o primeiro
// quadro, e o clipe do gravador abre saindo do preto: o card ficava todo preto até alguém
// dar play. A miniatura (subs/<id>.thumb.jpg, 320 px) é a mesma capa, para o sendVideo do
// Telegram, que senão usa o primeiro quadro.

//go:embed brand/watermark.png
var watermarkPNG []byte

// posterVersion muda quando a capa muda de cara: a URL ganha ?v= e o navegador busca a nova.
const posterVersion = "2"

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
	return "/m/" + c.ID + ".jpg?v=" + posterVersion
}

func (s *Store) posterPath(id string) string { return filepath.Join(s.dir, "subs", id+".capa.jpg") }
func (s *Store) thumbPath(id string) string  { return filepath.Join(s.dir, "subs", id+".thumb.jpg") }

// oldPosterPath é a capa sem logo, de antes; sai quando a nova é feita.
func (s *Store) oldPosterPath(id string) string { return filepath.Join(s.dir, "subs", id+".jpg") }

// removePoster apaga a capa e a miniatura do clipe (e a capa velha, sem logo).
func (s *Store) removePoster(id string) {
	os.Remove(s.posterPath(id))
	os.Remove(s.thumbPath(id))
	os.Remove(s.oldPosterPath(id))
}

// watermark põe o logo na pasta dos clipes (o ffmpeg lê de arquivo).
func (s *Store) watermark() (string, error) {
	p := filepath.Join(s.dir, "subs", "bnf-watermark.png")
	if st, err := os.Stat(p); err == nil && st.Size() == int64(len(watermarkPNG)) {
		return p, nil
	}
	tmp := p + "." + newID() + ".tmp"
	if err := os.WriteFile(tmp, watermarkPNG, 0o644); err != nil {
		return "", err
	}
	return p, os.Rename(tmp, p)
}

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
	mark, err := s.watermark()
	if err != nil {
		return "", err
	}
	if err := makePoster(ctx, video, out, mark, c.Source == SourceBNF); err != nil {
		return "", err
	}
	os.Remove(s.oldPosterPath(id))
	return out, nil
}

// Thumb devolve a miniatura do clipe para o Telegram (a capa em 320 px), gerando na primeira vez.
func (s *Store) Thumb(ctx context.Context, id string) (string, error) {
	poster, err := s.Poster(ctx, id)
	if err != nil {
		return "", err
	}
	out := s.thumbPath(id)
	if t, err := os.Stat(out); err == nil && t.Size() > 0 {
		if p, err := os.Stat(poster); err == nil && !t.ModTime().Before(p.ModTime()) {
			return out, nil
		}
	}
	posterMu.Lock()
	defer posterMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tmp := fmt.Sprintf("%s.%s.tmp.jpg", strings.TrimSuffix(out, ".jpg"), newID())
	defer os.Remove(tmp)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-i", poster, "-vf", "scale='min(320,iw)':'min(320,ih)':force_original_aspect_ratio=decrease", "-q:v", "5", tmp)
	if msg, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(msg)))
	}
	return out, os.Rename(tmp, out)
}

// makePoster tira o quadro a uns 40% do vídeo, quando a ação já começou e antes da
// câmera lenta do fim. O filtro thumbnail escolhe, entre os quadros seguintes, o mais
// parecido com a média, que foge do quadro borrado de um movimento rápido. O logo vai no
// mesmo lugar do vídeo do gravador (abaixo do radar); no clipe mandado à mão, que pode ser
// de celular e em pé, vai no canto de baixo à direita.
func makePoster(ctx context.Context, video, out, mark string, bnf bool) error {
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
			"-ss", strconv.FormatFloat(at, 'f', 2, 64), "-i", video, "-i", mark,
			"-filter_complex", posterFilter(bnf), "-frames:v", "1", "-q:v", "4", tmp)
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

// posterFilter é o filtro da capa: o quadro em até 960 px e o logo com 70 px (7% dos 960).
func posterFilter(bnf bool) string {
	pos := "x=main_w*40/1920:y=main_h*420/1080" // o mesmo lugar do vídeo do gravador
	if !bnf {
		pos = "x=main_w-overlay_w-20:y=main_h-overlay_h-20"
	}
	return "[0:v]thumbnail=24,scale='min(960,iw)':-2[p];" +
		"[1:v]scale=70:70,format=rgba,colorchannelmixer=aa=0.9[l];[p][l]overlay=" + pos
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
		os.Remove(s.thumbPath(c.ID)) // a miniatura velha é da capa sem logo
		if _, err := s.Poster(ctx, c.ID); err == nil {
			made++
		}
	}
	return made
}
