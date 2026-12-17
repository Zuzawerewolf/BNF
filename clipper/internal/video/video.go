// Package video grava a tela onde o CS2 toca a demo e depois corta e comprime o clipe.
//
// A gravação é um comando externo (gpu-screen-recorder ou ffmpeg com NVENC) que para com
// SIGINT e fecha o arquivo direito. O corte usa o ffmpeg: o vídeo final começa exatamente
// quando a demo voltou a andar, mesmo que o gravador tenha levado um tempo para começar.
package video

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// GSR é o gravador padrão: gpu-screen-recorder na tela inteira, 60 fps, com o som do jogo.
var GSR = []string{"gpu-screen-recorder", "-w", "screen", "-f", "60", "-k", "h264", "-q", "very_high",
	"-a", "default_output", "-c", "mkv", "-o", "{out}"}

// FFmpegNVENC grava com o ffmpeg direto do X, para máquinas sem gpu-screen-recorder (o Debian
// não empacota). O som vem do monitor da saída padrão (o som do jogo, não o microfone) e o
// cursor fica de fora.
var FFmpegNVENC = []string{"ffmpeg", "-loglevel", "error", "-y",
	"-thread_queue_size", "512", "-f", "x11grab", "-draw_mouse", "0", "-framerate", "60",
	"-video_size", "1920x1080", "-i", "{display}",
	"-thread_queue_size", "512", "-f", "pulse", "-i", "@DEFAULT_MONITOR@",
	"-c:v", "h264_nvenc", "-preset", "p5", "-cq", "18", "-c:a", "aac", "-b:a", "192k", "{out}"}

// Recorder sobe o comando de gravação.
type Recorder struct {
	Cmd     []string // com {out} e, se quiser, {display}
	Display string
	Log     func(format string, args ...any)
}

// Recording é uma gravação em andamento.
type Recording struct {
	cmd     *exec.Cmd
	done    chan error
	Started time.Time // quando o processo subiu: o vídeo começa um pouco depois
	Out     string
}

func expand(tmpl []string, vars map[string]string) []string {
	out := make([]string, len(tmpl))
	for i, a := range tmpl {
		for k, v := range vars {
			a = strings.ReplaceAll(a, "{"+k+"}", v)
		}
		out[i] = a
	}
	return out
}

// Start começa a gravar em out.
func (r *Recorder) Start(out string) (*Recording, error) {
	tmpl := r.Cmd
	if len(tmpl) == 0 {
		tmpl = GSR
	}
	display := r.Display
	if display == "" {
		display = os.Getenv("DISPLAY")
	}
	args := expand(tmpl, map[string]string{"out": out, "display": display})
	cmd := exec.Command(args[0], args[1:]...)
	if display != "" {
		cmd.Env = append(os.Environ(), "DISPLAY="+display)
	}
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("gravador: %w", err)
	}
	rec := &Recording{cmd: cmd, done: make(chan error, 1), Started: time.Now(), Out: out}
	go func() { rec.done <- cmd.Wait() }()
	// Se o gravador morrer logo de cara (tela errada, sem GPU), melhor saber agora.
	select {
	case err := <-rec.done:
		return nil, fmt.Errorf("gravador saiu logo ao começar: %v", err)
	case <-time.After(700 * time.Millisecond):
	}
	return rec, nil
}

// Stop para a gravação com SIGINT e espera o arquivo fechar.
func (rec *Recording) Stop() error {
	rec.cmd.Process.Signal(syscall.SIGINT)
	select {
	case err := <-rec.done:
		var ee *exec.ExitError
		if err != nil && !errors.As(err, &ee) {
			return err
		}
	case <-time.After(20 * time.Second):
		rec.cmd.Process.Kill()
		<-rec.done
		return errors.New("gravador não parou com SIGINT")
	}
	st, err := os.Stat(rec.Out)
	if err != nil {
		return fmt.Errorf("gravador não deixou o arquivo: %w", err)
	}
	if st.Size() < 10<<10 {
		return errors.New("gravação vazia")
	}
	return nil
}

// Encode ajusta o vídeo final.
type Encode struct {
	FFmpeg   string  `json:"ffmpeg"`   // padrão "ffmpeg"
	CRF      int     `json:"crf"`      // padrão 20
	Preset   string  `json:"preset"`   // padrão "medium"
	Height   int     `json:"height"`   // altura final (padrão 1080; 0 mantém)
	Vertical bool    `json:"vertical"` // corta 9:16 no meio, para Shorts/Reels
	Fade     float64 `json:"fade"`     // segundos de fade no começo e no fim (padrão 0,25)
	Caption  string  `json:"caption"`  // texto no canto (vazio: sem texto)
	Font     string  `json:"font"`     // arquivo de fonte para o texto
}

// Args monta a linha do ffmpeg que corta [skip, skip+length] de in para out.
func (e Encode) Args(in, out string, skip, length time.Duration) []string {
	crf := e.CRF
	if crf <= 0 {
		crf = 20
	}
	preset := e.Preset
	if preset == "" {
		preset = "medium"
	}
	fade := e.Fade
	if fade == 0 {
		fade = 0.25
	}
	sec := func(d time.Duration) string { return strconv.FormatFloat(d.Seconds(), 'f', 3, 64) }
	var vf []string
	switch {
	case e.Vertical:
		vf = append(vf, "crop=ih*9/16:ih", "scale=1080:1920")
	case e.Height > 0:
		vf = append(vf, fmt.Sprintf("scale=-2:%d", e.Height))
	default:
		vf = append(vf, "scale=-2:1080")
	}
	end := length.Seconds()
	if fade > 0 && end > 3*fade {
		vf = append(vf, fmt.Sprintf("fade=t=in:st=0:d=%.2f", fade), fmt.Sprintf("fade=t=out:st=%.3f:d=%.2f", end-fade, fade))
	}
	if e.Caption != "" {
		txt := strings.NewReplacer(`\`, `\\`, `'`, `’`, `:`, `\:`, `%`, `\%`).Replace(e.Caption)
		dt := "drawtext=text='" + txt + "':fontcolor=white@0.85:fontsize=h/28:x=w*0.03:y=h-h*0.07:shadowcolor=black@0.6:shadowx=2:shadowy=2"
		if e.Font != "" {
			dt += ":fontfile='" + strings.ReplaceAll(e.Font, "'", "") + "'"
		}
		vf = append(vf, dt)
	}
	vf = append(vf, "format=yuv420p")
	af := ""
	if fade > 0 && end > 3*fade {
		af = fmt.Sprintf("afade=t=in:st=0:d=%.2f,afade=t=out:st=%.3f:d=%.2f", fade, end-fade, fade)
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-ss", sec(skip), "-i", in, "-t", sec(length),
		"-vf", strings.Join(vf, ","), "-c:v", "libx264", "-preset", preset, "-crf", strconv.Itoa(crf),
		"-maxrate", "14M", "-bufsize", "28M", "-r", "60"}
	if af != "" {
		args = append(args, "-af", af)
	}
	return append(args, "-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart", out)
}

// Run corta e comprime.
func (e Encode) Run(ctx context.Context, in, out string, skip, length time.Duration) error {
	bin := e.FFmpeg
	if bin == "" {
		bin = "ffmpeg"
	}
	cmd := exec.CommandContext(ctx, bin, e.Args(in, out, skip, length)...)
	msg, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(string(msg)))
	}
	return nil
}

// ErrFrozen é o vídeo que saiu quase todo parado: aviso de erro, tela preta ou loading no lugar
// da demo. Clipe assim não vai para o site.
var ErrFrozen = errors.New("o vídeo saiu parado: o jogo não mostrou a demo")

var freezeRe = regexp.MustCompile(`freeze_(start|duration): ([0-9.]+)`)

// Frozen diz que fração (0 a 1) do vídeo fica parada por 2 s ou mais, pelo freezedetect do
// ffmpeg. Um trecho parado que vai até o fim conta até o fim.
func Frozen(ctx context.Context, ffmpeg, path string, length time.Duration) (float64, error) {
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	if length <= 0 {
		return 0, nil
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-nostats", "-i", path, "-an",
		"-vf", "freezedetect=n=0.003:d=2", "-f", "null", "-")
	msg, err := cmd.CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("ffmpeg freezedetect: %v", err)
	}
	var frozen, open float64
	inFreeze := false
	for _, m := range freezeRe.FindAllStringSubmatch(string(msg), -1) {
		v, _ := strconv.ParseFloat(m[2], 64)
		if m[1] == "start" {
			open, inFreeze = v, true
			continue
		}
		frozen += v
		inFreeze = false
	}
	if inFreeze {
		frozen += max(length.Seconds()-open, 0)
	}
	return min(frozen/length.Seconds(), 1), nil
}

// Screenshot salva um quadro da tela (x11grab) em out, para conferir o que o jogo mostrava.
func Screenshot(ctx context.Context, ffmpeg, display, out string) error {
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-y", "-f", "x11grab",
		"-draw_mouse", "0", "-i", display, "-frames:v", "1", "-vf", "scale=960:-2", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("print da tela: %v: %s", err, strings.TrimSpace(string(msg)))
	}
	return nil
}
