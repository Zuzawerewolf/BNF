// Package cs2game mantém o CS2 aberto de fundo, com o plugin carregado, para o gravador não
// abrir e fechar o jogo a cada partida. A janela fica atrás das outras (o Frigate continua na
// frente) e o jogo roda a poucos quadros por segundo enquanto espera; na gravação ele solta o
// limite, porque o quadro a quadro não depende do relógio.
//
// O jogo fecha quando a máquina fica em uso (Sunshine com cliente, outro jogo aberto) e volta a
// abrir quando ela fica livre.
package cs2game

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/console"
)

// Game é o CS2 residente. Os campos são a configuração; o resto é estado interno.
type Game struct {
	Launch  []string // comando que abre o CS2
	Display string   // DISPLAY do X (":0")
	Netcon  string   // endereço do -netconport (padrão 127.0.0.1:29001)
	// Install põe o plugin e as pastas de saída no lugar antes de abrir o jogo; undo desfaz
	// quando o jogo fecha.
	Install func() (undo func(), err error)
	// Hooked diz se o plugin já carregou (lido do log dele).
	Hooked func() bool
	// Idle são os comandos de quando o jogo está esperando (limite de quadros baixo, sem som
	// e sem dormir sem foco); Busy, os de quando ele grava.
	Idle, Work []string
	Boot       time.Duration // espera o menu ficar pronto depois do plugin (padrão 30 s)
	Log        func(format string, args ...any)

	// Front é o (pedaço do) nome da janela que tem que ficar na frente quando o jogo abre (o
	// Frigate). Vazio devolve o foco para a janela que estava na frente antes.
	Front string
	// Plugin é o endereço do servidor WebSocket que o plugin procura (padrão 127.0.0.1:4574).
	Plugin string

	mu      sync.Mutex
	hub     *Hub
	nc      *console.Netcon
	undo    func()
	closing bool
}

// ErrClosed: o jogo fechou no meio (máquina em uso, a conta entrou em outro lugar, crash).
var ErrClosed = errors.New("o CS2 fechou")

func (g *Game) logf(format string, args ...any) {
	if g.Log != nil {
		g.Log(format, args...)
	}
}

// Running diz se há um CS2 aberto (do gravador ou não).
func Running() bool { return exec.Command("pgrep", "-x", "cs2").Run() == nil }

// Up diz se o CS2 do gravador está aberto e pronto.
func (g *Game) Up() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.nc != nil && Running()
}

// Ensure abre o jogo se ele não estiver aberto e devolve o console dele.
func (g *Game) Ensure(ctx context.Context) (*console.Netcon, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.nc != nil {
		if Running() {
			return g.nc, nil
		}
		g.logf("o CS2 fechou sozinho; abrindo de novo")
		g.cleanup()
	}
	if Running() {
		return nil, errors.New("já tem um CS2 aberto que não é do gravador")
	}
	if len(g.Launch) == 0 {
		return nil, errors.New("cs2.launch vazio")
	}
	if g.Install != nil {
		undo, err := g.Install()
		if err != nil {
			if undo != nil {
				undo()
			}
			return nil, err
		}
		g.undo = undo
	}
	g.hub = &Hub{Addr: g.Plugin, Log: g.Log}
	if err := g.hub.Start(); err != nil {
		g.hub = nil
		g.cleanup()
		return nil, err
	}
	prev := activeWindow(g.Display)
	cmd := exec.Command(g.Launch[0], g.Launch[1:]...)
	cmd.Env = append(os.Environ(), "SteamAppId=730", "SteamGameId=730")
	if g.Display != "" {
		cmd.Env = append(cmd.Env, "DISPLAY="+g.Display)
	}
	g.logf("abrindo o CS2 de fundo")
	if err := cmd.Start(); err != nil {
		g.cleanup()
		return nil, fmt.Errorf("abrindo o CS2: %w", err)
	}
	go cmd.Wait()
	go hide(g.Display, prev, g.Front, 3*time.Minute)

	addr := g.Netcon
	if addr == "" {
		addr = "127.0.0.1:29001"
	}
	nc, err := console.DialNetcon(addr, 3*time.Minute)
	if err != nil {
		kill()
		g.cleanup()
		return nil, err
	}
	if os.Getenv("BNF_CONSOLE") != "" {
		nc.Output = func(line string) { g.logf("console: %s", line) }
	}
	g.nc = nc
	start := time.Now()
	for g.Hooked != nil && !g.Hooked() {
		if err := sleep(ctx, 2*time.Second); err != nil {
			g.quit()
			return nil, err
		}
		if !Running() || time.Since(start) > 4*time.Minute {
			g.quit()
			return nil, errors.New("o plugin não carregou no CS2 (veja csdm.log); um update do CS2 pode ter quebrado o plugin")
		}
	}
	boot := g.Boot
	if boot <= 0 {
		boot = 30 * time.Second
	}
	if err := sleep(ctx, boot); err != nil {
		g.quit()
		return nil, err
	}
	if err := nc.Send(g.Idle...); err != nil {
		g.quit()
		return nil, err
	}
	g.logf("CS2 aberto de fundo, esperando partida")
	return nc, nil
}

// reEnd é o eco que o roteiro da demo manda no fim (ver movie.EndMark): a linha sozinha. O
// plugin imprime o JSON inteiro no console quando carrega, com o comando "echo bnf_fim_da_demo"
// dentro; esse não pode contar.
var reEnd = regexp.MustCompile(`(?m)^\s*bnf_fim_da_demo\s*$`)

// Play toca a demo no jogo aberto e espera o roteiro dela chegar ao fim.
func (g *Game) Play(ctx context.Context, demo string, timeout time.Duration) error {
	nc, err := g.Ensure(ctx)
	if err != nil {
		return err
	}
	g.mu.Lock()
	hub := g.hub
	g.mu.Unlock()
	if hub == nil || !hub.WaitConnected(time.Minute) {
		return errors.New("o plugin não conectou no gravador (porta 4574)")
	}
	nc.Drain()
	if err := nc.Send(g.Work...); err != nil {
		return err
	}
	// O plugin lê o <demo>.json e manda o playdemo ele mesmo.
	if err := hub.PlayDemo(demo); err != nil {
		return err
	}
	defer nc.Send(append([]string{"disconnect"}, g.Idle...)...)
	end := time.Now().Add(timeout)
	for {
		if nc.WaitFor(reEnd, 2*time.Second) {
			return nil
		}
		if err := ctx.Err(); err != nil {
			nc.Send("disconnect")
			return err
		}
		if !Running() {
			g.mu.Lock()
			g.cleanup()
			g.mu.Unlock()
			return ErrClosed
		}
		if time.Now().After(end) {
			nc.Send("disconnect")
			return fmt.Errorf("a gravação passou de %v", timeout)
		}
	}
}

// Close fecha o jogo (se for do gravador) e desfaz a instalação do plugin.
func (g *Game) Close(why string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.nc == nil && g.undo == nil {
		return
	}
	g.logf("fechando o CS2 de fundo (%s)", why)
	g.quit()
}

// quit fecha o jogo e limpa; chamar com mu.
func (g *Game) quit() {
	if g.nc != nil {
		g.nc.Send("quit")
	}
	for range 20 {
		if !Running() {
			break
		}
		time.Sleep(time.Second)
	}
	kill()
	g.cleanup()
}

func (g *Game) cleanup() {
	if g.hub != nil {
		g.hub.Close()
		g.hub = nil
	}
	if g.nc != nil {
		g.nc.Close()
		g.nc = nil
	}
	if g.undo != nil {
		g.undo()
		g.undo = nil
	}
}

func kill() {
	if !Running() {
		return
	}
	exec.Command("pkill", "-x", "cs2").Run()
	for range 10 {
		if !Running() {
			return
		}
		time.Sleep(time.Second)
	}
	exec.Command("pkill", "-9", "-x", "cs2").Run()
}

// Kicked diz se o jogo avisou que a conta entrou em outro lugar (alguém abriu o CS2 na mesma
// conta em outro PC).
func (g *Game) Kicked() bool {
	g.mu.Lock()
	nc := g.nc
	g.mu.Unlock()
	return nc != nil && nc.WaitFor(reKick, 0)
}

var reKick = regexp.MustCompile(`(?i)logged ?in ?elsewhere|LoggedInElsewhere|LogonSessionReplaced`)

// Sleep espera d ou o ctx acabar.
func Sleep(ctx context.Context, d time.Duration) error { return sleep(ctx, d) }

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// activeWindow é a janela em foco agora (para devolver o foco depois que o CS2 abrir).
func activeWindow(display string) string {
	out, err := x(display, "xdotool", "getactivewindow").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// hide espera a janela do CS2 aparecer, manda ela para trás de todas e põe na frente a janela
// front (pelo nome) ou, sem ela, a que estava na frente antes. Se a de antes estava em tela
// cheia (o Grafana do atalho da tela, por exemplo), é ela que volta: alguém escolheu ela.
func hide(display, prev, front string, wait time.Duration) {
	if front != "" && !fullscreen(display, prev) {
		if out, err := x(display, "xdotool", "search", "--name", front).Output(); err == nil {
			if ids := strings.Fields(string(out)); len(ids) > 0 {
				prev = ids[0]
			}
		}
	}
	end := time.Now().Add(wait)
	for time.Now().Before(end) {
		time.Sleep(2 * time.Second)
		out, err := x(display, "xdotool", "search", "--class", "cs2").Output()
		if err != nil {
			continue
		}
		ids := strings.Fields(string(out))
		if len(ids) == 0 {
			continue
		}
		// A janela troca algumas vezes enquanto o jogo sobe: insiste por mais um tempo.
		for range 15 {
			for _, id := range ids {
				x(display, "wmctrl", "-i", "-r", id, "-b", "add,below,skip_taskbar,skip_pager").Run()
			}
			if prev != "" {
				x(display, "xdotool", "windowactivate", prev).Run()
				x(display, "xdotool", "windowraise", prev).Run()
			}
			time.Sleep(4 * time.Second)
			if out, err := x(display, "xdotool", "search", "--class", "cs2").Output(); err == nil {
				ids = strings.Fields(string(out))
			}
		}
		return
	}
}

// fullscreen diz se a janela está em tela cheia.
func fullscreen(display, id string) bool {
	if id == "" {
		return false
	}
	out, err := x(display, "xprop", "-id", id, "_NET_WM_STATE").Output()
	return err == nil && strings.Contains(string(out), "_NET_WM_STATE_FULLSCREEN")
}

// FrontActive diz se a janela da frente (Front, o Frigate) é a ativa. Com outra na frente (o
// Grafana do atalho da tela, que fica parado) tela parada é normal e não é para mexer.
func (g *Game) FrontActive() bool {
	if g.Front == "" {
		return true
	}
	out, err := x(g.Display, "xdotool", "getactivewindow", "getwindowname").Output()
	return err == nil && strings.Contains(string(out), g.Front)
}

func x(display, name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	if display != "" {
		cmd.Env = append(os.Environ(), "DISPLAY="+display)
	}
	return cmd
}

// ScreenStill diz se a tela não mudou em 2 s. Com o CS2 aberto, o Chromium do Frigate às
// vezes para de desenhar e a tela fica no último quadro do jogo; as câmeras têm relógio, então
// duas fotos iguais quer dizer tela travada. As fotos são pequenas e em cinza: qualquer
// mudança de pixel nas câmeras ao vivo aparece.
func ScreenStill(ctx context.Context, display string) (bool, error) {
	if display == "" {
		display = ":0"
	}
	shot := func() ([]byte, error) {
		out, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "x11grab", "-i", display,
			"-frames:v", "1", "-vf", "scale=160:90,format=gray", "-f", "rawvideo", "-").Output()
		if err == nil && len(out) == 0 {
			err = errors.New("x11grab sem imagem")
		}
		return out, err
	}
	a, err := shot()
	if err != nil {
		return false, err
	}
	if err := Sleep(ctx, 2*time.Second); err != nil {
		return false, err
	}
	b, err := shot()
	if err != nil {
		return false, err
	}
	return bytes.Equal(a, b), nil
}
