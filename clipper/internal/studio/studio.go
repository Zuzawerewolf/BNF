// Package studio grava os lances de uma demo no CS2: abre o jogo se preciso, toca a demo, pula
// para cada lance, liga o gravador, solta a demo seguindo o roteiro do director e corta o vídeo.
package studio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/console"
	"github.com/Zuzawerewolf/BNF/clipper/internal/director"
	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
	"github.com/Zuzawerewolf/BNF/clipper/internal/video"
)

// Game sabe abrir o CS2 e falar com o console dele.
type Game struct {
	// CSGODir é a pasta game/csgo da instalação do CS2.
	CSGODir string
	// Launch abre o jogo (por exemplo steam -applaunch 730 ... +exec bnf_clipper).
	Launch []string
	// Process é o nome do processo do jogo para saber se ele já está aberto (padrão cs2).
	Process string
	// Connect abre o console depois que o jogo subiu.
	Connect func() (console.Console, error)
	// Boot é quanto esperar o jogo abrir antes de tentar o console (padrão 60 s).
	Boot time.Duration
	// LoadWait é quanto esperar a demo carregar depois do playdemo (padrão 25 s).
	LoadWait time.Duration
	Display  string
	Log      func(format string, args ...any)

	con    console.Console
	opened bool // fomos nós que abrimos o jogo (só então o Close fecha)
}

func (g *Game) logf(format string, args ...any) {
	if g.Log != nil {
		g.Log(format, args...)
	}
}

func (g *Game) running() bool {
	return exec.Command("pgrep", "-x", g.process()).Run() == nil
}

// Console abre o jogo se preciso e devolve o console.
func (g *Game) Console(ctx context.Context) (console.Console, error) {
	if g.con != nil {
		return g.con, nil
	}
	if len(g.Launch) > 0 && !g.running() {
		g.logf("abrindo o CS2")
		cmd := exec.Command(g.Launch[0], g.Launch[1:]...)
		if g.Display != "" {
			cmd.Env = append(os.Environ(), "DISPLAY="+g.Display)
		}
		if err := cmd.Start(); err != nil {
			return nil, fmt.Errorf("abrindo o CS2: %w", err)
		}
		go cmd.Wait() // o steam -applaunch volta logo; o jogo segue sozinho
		g.opened = true
		boot := g.Boot
		if boot <= 0 {
			boot = 60 * time.Second
		}
		if err := sleep(ctx, boot); err != nil {
			return nil, err
		}
	}
	con, err := g.Connect()
	if err != nil {
		return nil, err
	}
	g.con = con
	g.cover()
	return con, nil
}

// cover põe a janela do jogo em tela cheia por cima do painel da área de trabalho. O -fullscreen
// do CS2 sozinho deixa o painel do XFCE aparecendo na gravação. Sem o wmctrl, só avisa.
func (g *Game) cover() {
	p := g.process()
	cmd := exec.Command("wmctrl", "-x", "-r", p+"."+p, "-b", "add,fullscreen,above")
	if g.Display != "" {
		cmd.Env = append(os.Environ(), "DISPLAY="+g.Display)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		g.logf("não consegui pôr o CS2 em tela cheia (wmctrl): %v %s", err, strings.TrimSpace(string(out)))
	}
}

// Drop esquece o console (depois de um erro) para reconectar na próxima.
func (g *Game) Drop() {
	if g.con != nil {
		g.con.Close()
		g.con = nil
	}
}

// Close fecha o jogo, se foi o gravador que abriu, para devolver a tela: manda quit no console
// e, se em 20 s ele não sair, termina o processo. Um CS2 aberto por outra pessoa fica.
func (g *Game) Close() {
	if !g.opened {
		g.Drop()
		return
	}
	g.opened = false
	if !g.running() {
		g.Drop()
		return
	}
	g.logf("fechando o CS2")
	if g.con != nil {
		g.con.Send("quit")
	}
	g.Drop()
	for range 20 {
		if !g.running() {
			return
		}
		time.Sleep(time.Second)
	}
	exec.Command("pkill", "-x", g.process()).Run()
}

func (g *Game) process() string {
	if g.Process == "" {
		return "cs2"
	}
	return g.Process
}

var safeName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// Load copia a demo para dentro do jogo e manda tocar.
func (g *Game) Load(ctx context.Context, demoPath, name string) error {
	con, err := g.Console(ctx)
	if err != nil {
		return err
	}
	name = safeName.ReplaceAllString(name, "_")
	dir := filepath.Join(g.CSGODir, "replays", "bnf")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Só uma demo por vez dentro do jogo: apaga as anteriores.
	old, _ := filepath.Glob(filepath.Join(dir, "*.dem"))
	for _, f := range old {
		os.Remove(f)
	}
	dst := filepath.Join(dir, name+".dem")
	if err := copyFile(demoPath, dst); err != nil {
		return err
	}
	// O disconnect recarrega o menu e descarta um playdemo mandado junto: espera antes.
	if err := con.Send("disconnect"); err != nil {
		g.Drop()
		return err
	}
	if err := sleep(ctx, 3*time.Second); err != nil {
		return err
	}
	w, waits := con.(console.Waiter)
	if waits {
		w.Drain()
	}
	if err := con.Send("playdemo replays/bnf/" + name); err != nil {
		g.Drop()
		return err
	}
	wait := g.LoadWait
	if wait <= 0 {
		wait = 25 * time.Second
	}
	if waits {
		// Espera a demo carregar e o jogo terminar de carregar os recursos do mapa: um pulo
		// enquanto ele carrega derruba o CS2 ("CopyNewEntity: invalid class index").
		if !w.WaitFor(demoLoaded, 90*time.Second) {
			return fmt.Errorf("a demo não carregou em 90 s")
		}
		if !w.WaitFor(resourcesLoaded, wait) {
			g.logf("o jogo não avisou o fim do carregamento; seguindo")
		}
		if err := sleep(ctx, 3*time.Second); err != nil {
			return err
		}
	} else if err := sleep(ctx, wait); err != nil {
		return err
	}
	// demoui liga e desliga a barra de controle da demo, que volta a cada demo carregada.
	return con.Send("demo_pause", "demoui")
}

var (
	demoLoaded      = regexp.MustCompile(`received full update`)
	resourcesLoaded = regexp.MustCompile(`SetIgnorePacketsForResourceLoading\(false\)`)
)

// seek pula para o tick e para ali. Com um console que lê o jogo, espera a confirmação
// ("Demo Skipping finished at tick N") e tenta de novo até três vezes, como o auto-highlights;
// sem ele, espera SeekWait.
func (s *Studio) seek(ctx context.Context, con console.Console, tick int) error {
	gotoTick := fmt.Sprintf("demo_gototick %d", tick)
	w, ok := con.(console.Waiter)
	if !ok {
		if err := con.Send(gotoTick, "demo_pause"); err != nil {
			return err
		}
		return sleep(ctx, s.seekWait())
	}
	done := regexp.MustCompile(fmt.Sprintf(`Demo Skipping finished at tick %d\b`, tick))
	for try := 1; try <= 3; try++ {
		w.Drain()
		if err := con.Send(gotoTick, "demo_pause"); err != nil {
			return err
		}
		if w.WaitFor(done, 12*time.Second) {
			return sleep(ctx, 500*time.Millisecond)
		}
		s.Game.logf("o jogo não confirmou o pulo para o tick %d (tentativa %d)", tick, try)
		// Uma pausa travada ignora o próximo pulo: anda e para antes de tentar de novo.
		con.Send("demo_resume")
		sleep(ctx, 150*time.Millisecond)
		con.Send("demo_pause")
		sleep(ctx, 400*time.Millisecond)
	}
	return fmt.Errorf("o jogo não confirmou o pulo para o tick %d", tick)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst + ".tmp")
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(dst+".tmp", dst)
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Starter liga o gravador (video.Recorder; nos testes, um de mentira).
type Starter interface {
	Start(out string) (Stopper, error)
}

type Stopper interface {
	Stop() error
	StartedAt() time.Time
}

// Recorder adapta o video.Recorder.
type Recorder struct{ *video.Recorder }

type recording struct{ *video.Recording }

func (r recording) StartedAt() time.Time { return r.Started }

func (r Recorder) Start(out string) (Stopper, error) {
	rec, err := r.Recorder.Start(out)
	if err != nil {
		return nil, err
	}
	return recording{rec}, nil
}

// Encoder corta o vídeo (video.Encode).
type Encoder interface {
	Run(ctx context.Context, in, out string, skip, length time.Duration) error
}

// Studio grava lances de uma demo já carregada.
type Studio struct {
	Game     *Game
	Rec      Starter
	Enc      Encoder
	Commands director.Commands
	Director director.Options
	// Settle é a espera depois de pular para o lance, para o mundo carregar (padrão 2,5 s).
	Settle time.Duration
	// Lead é quanto gravar antes de soltar a demo (padrão 1,5 s).
	Lead time.Duration
	// Sync soma ao corte: positivo se o vídeo do gravador começa atrasado (calibrar uma vez).
	Sync time.Duration
	// Hide são comandos para limpar a tela antes de gravar.
	Hide []string
	// SeekWait é quanto esperar o demo_gototick terminar antes de apontar a câmera (padrão 2,5 s).
	SeekWait time.Duration
	// Verify confere o clipe pronto (por exemplo, se o vídeo não ficou parado num aviso de
	// erro). Erro aqui descarta o clipe. Nil: não confere.
	Verify func(ctx context.Context, out string, length time.Duration) error
	// Shot guarda um print da tela com esse nome, para depois ver o que o jogo mostrava.
	// Nil: sem print.
	Shot func(ctx context.Context, name string)
	Log  func(format string, args ...any)
}

func (s *Studio) logf(format string, args ...any) {
	if s.Log != nil {
		s.Log(format, args...)
	}
}

// Record grava um lance em out (mp4 final). work guarda o vídeo cru, que é apagado.
func (s *Studio) Record(ctx context.Context, m highlight.Match, mo highlight.Moment, work, out string) error {
	con, err := s.Game.Console(ctx)
	if err != nil {
		return err
	}
	sc := director.Plan(m, mo, s.Commands, s.Director)
	settle, lead := s.Settle, s.Lead
	if settle <= 0 {
		settle = 2500 * time.Millisecond
	}
	if lead <= 0 {
		lead = 1500 * time.Millisecond
	}
	// Volta um pouco antes do começo e limpa a tela; espera o mundo carregar e só então pula
	// para o começo do lance. O pulo recria o espectador e esquece o spec_player, então a
	// câmera é apontada depois dele.
	pre := sc.StartTick - int(m.TickRate/2)
	if err := s.seek(ctx, con, max(pre, 1)); err != nil {
		s.Game.Drop()
		return err
	}
	if err := con.Send(s.Hide...); err != nil {
		s.Game.Drop()
		return err
	}
	if err := sleep(ctx, settle); err != nil {
		return err
	}
	if err := s.seek(ctx, con, sc.StartTick); err != nil {
		s.Game.Drop()
		return err
	}
	if err := con.Send(sc.Setup...); err != nil {
		return err
	}
	if err := sleep(ctx, 700*time.Millisecond); err != nil {
		return err
	}

	raw := filepath.Join(work, "raw-"+safeName.ReplaceAllString(mo.Key("m"), "_")+".mkv")
	defer os.Remove(raw)
	rec, err := s.Rec.Start(raw)
	if err != nil {
		return err
	}
	stopped := false
	defer func() {
		if !stopped {
			rec.Stop()
		}
	}()
	if err := sleep(ctx, lead); err != nil {
		return err
	}
	if err := con.Send("demo_resume"); err != nil {
		s.Game.Drop()
		return err
	}
	resumed := time.Now()
	for _, cue := range sc.Cues {
		if err := sleep(ctx, time.Until(resumed.Add(cue.At))); err != nil {
			return err
		}
		if err := con.Send(cue.Cmds...); err != nil {
			s.Game.Drop()
			return err
		}
	}
	if err := sleep(ctx, time.Until(resumed.Add(sc.Length+500*time.Millisecond))); err != nil {
		return err
	}
	con.Send("demo_pause", "demo_timescale 1")
	stopped = true
	if err := rec.Stop(); err != nil {
		return err
	}
	skip := resumed.Sub(rec.StartedAt()) + s.Sync
	if skip < 0 {
		skip = 0
	}
	s.logf("cortando %s: pula %.2fs, %.2fs de clipe", mo.Title, skip.Seconds(), sc.Length.Seconds())
	if err := s.Enc.Run(ctx, raw, out, skip, sc.Length); err != nil {
		return err
	}
	if _, err := os.Stat(out); err != nil {
		return errors.New("o corte não gerou o vídeo")
	}
	if s.Verify != nil {
		if err := s.Verify(ctx, out, sc.Length); err != nil {
			os.Remove(out)
			s.shot(ctx, "falha-"+mo.Key("m"))
			return err
		}
	}
	return nil
}

func (s *Studio) shot(ctx context.Context, name string) {
	if s.Shot != nil {
		s.Shot(ctx, safeName.ReplaceAllString(name, "_"))
	}
}

// DefaultHide limpa a tela: só o killfeed e a mira, sem nomes de quem assiste.
var DefaultHide = []string{"sv_cheats 1", "cl_draw_only_deathnotices 1", "spec_show_xray 0", "r_show_build_info 0", "cl_spec_show_bindings 0", "cl_trueview_show_status 0"}

// Describe mostra o roteiro de cada lance sem abrir o jogo (bnf-clipper demo --script).
func Describe(m highlight.Match, moments []highlight.Moment, cmds director.Commands, o director.Options) string {
	var b strings.Builder
	for _, mo := range moments {
		fmt.Fprintf(&b, "== %s (%s, round %d, nota %.1f)\n", mo.Title, mo.Name, mo.Round, mo.Score)
		b.WriteString(director.Plan(m, mo, cmds, o).String())
	}
	return b.String()
}

// Load toca a demo no jogo (atalho para Game.Load) e guarda um print de como a tela ficou.
func (s *Studio) Load(ctx context.Context, demoPath, name string) error {
	err := s.Game.Load(ctx, demoPath, name)
	s.shot(ctx, "demo-carregada")
	return err
}

func (s *Studio) seekWait() time.Duration {
	if s.SeekWait > 0 {
		return s.SeekWait
	}
	return 2500 * time.Millisecond
}
