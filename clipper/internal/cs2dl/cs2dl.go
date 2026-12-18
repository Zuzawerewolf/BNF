// Package cs2dl baixa a demo de uma partida pelo próprio CS2, com o código de compartilhamento
// (CSGO-xxxxx-...), do mesmo jeito que o link steam://rungame/730/.../+csgo_download_match faz.
//
// É o caminho sem a conta do Game Coordinator: o CS2 usa a conta da Steam que está logada na
// máquina, pede o link ao GC sozinho e salva a demo em csgo/replays. O preço é abrir o jogo
// (uns 40 s) para cada partida.
package cs2dl

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/console"
	"github.com/Zuzawerewolf/BNF/clipper/internal/gc"
)

// Downloader abre o CS2, pede a partida no console (netcon) e fecha o jogo no fim.
type Downloader struct {
	CSGODir string   // …/game/csgo
	Launch  []string // comando do CS2, com -netconport
	Display string
	Netcon  string // padrão 127.0.0.1:29001
	// Boot é quanto esperar o menu carregar depois que o netcon abre (padrão 30 s).
	Boot time.Duration
	// Timeout é o máximo para a demo aparecer (padrão 10 min).
	Timeout time.Duration
	// Closed é chamado quando o jogo fecha (para o portão da máquina saber que foi ele).
	Closed func()
	// Game, se não for nil, é o CS2 aberto de fundo: a demo é pedida nele.
	Game interface {
		Ensure(ctx context.Context) (*console.Netcon, error)
		Close(why string)
	}
	Log func(format string, args ...any)
}

// ErrRunning é o CS2 já aberto: alguém está jogando ou outra coisa do gravador está com ele.
var ErrRunning = errors.New("o CS2 já está aberto")

var (
	reAsked   = regexp.MustCompile(`MatchInfo Download prepared|Match is downloaded`)
	rePending = regexp.MustCompile(`Pending downloads must be finished`)
	// A Valve já apagou a demo: não adianta pedir de novo (e cada pedido deixa um aviso aberto).
	reExpired = regexp.MustCompile(`match has expired`)
)

func (d *Downloader) logf(format string, args ...any) {
	if d.Log != nil {
		d.Log(format, args...)
	}
}

// Get baixa a partida do código e deixa a demo em dst.
func (d *Downloader) Get(ctx context.Context, code, dst string) error {
	// Com o jogo aberto de fundo, ele mesmo baixa; sem ele, um CS2 aberto é de outra pessoa.
	if d.Game == nil && running() {
		return ErrRunning
	}
	if d.Game == nil && len(d.Launch) == 0 {
		return errors.New("cs2.launch vazio")
	}
	_, outcome, _, err := Decode(code)
	if err != nil {
		return err
	}
	replays := filepath.Join(d.CSGODir, "replays")
	// O CS2 salva a demo como match730_<id do resultado, 21 dígitos>_<…>.dem. Se ela já estiver
	// lá (de outra vez), nem precisa abrir o jogo.
	pattern := filepath.Join(replays, fmt.Sprintf("match730_%021d_*.dem", outcome))
	if f := find(pattern); f != "" && fileSize(f) > 0 {
		d.logf("%s: demo já estava em %s", code, replays)
		return move(f, dst)
	}

	var nc *console.Netcon
	if d.Game != nil {
		// Jogo aberto de fundo: só pede a demo, sem abrir nem fechar.
		d.logf("%s: pedindo a demo ao CS2 aberto", code)
		var err error
		if nc, err = d.Game.Ensure(ctx); err != nil {
			return err
		}
	} else {
		cmd := exec.Command(d.Launch[0], d.Launch[1:]...)
		cmd.Env = append(os.Environ(), "SteamAppId=730", "SteamGameId=730")
		if d.Display != "" {
			cmd.Env = append(cmd.Env, "DISPLAY="+d.Display)
		}
		d.logf("%s: abrindo o CS2 para baixar a demo", code)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("abrindo o CS2: %w", err)
		}
		go cmd.Wait()
		defer func() {
			quit()
			if d.Closed != nil {
				d.Closed()
			}
		}()

		addr := d.Netcon
		if addr == "" {
			addr = "127.0.0.1:29001"
		}
		var err error
		if nc, err = console.DialNetcon(addr, 3*time.Minute); err != nil {
			return err
		}
		defer nc.Close()
		boot := d.Boot
		if boot <= 0 {
			boot = 30 * time.Second
		}
		if err := sleep(ctx, boot); err != nil {
			return err
		}
	}

	timeout := d.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	end := time.Now().Add(timeout)
	ask := func() error {
		nc.Drain()
		return nc.Send("csgo_download_match " + code)
	}
	if err := ask(); err != nil {
		return err
	}
	asked := time.Now()
	confirmed := false
	var last int64 = -1
	for time.Now().Before(end) {
		if err := sleep(ctx, 5*time.Second); err != nil {
			return err
		}
		if nc.WaitFor(reExpired, 0) {
			if d.Game != nil {
				d.Game.Close("limpar o aviso da partida expirada")
			}
			return fmt.Errorf("%w: a Valve já apagou a demo de %s", gc.ErrNoDemo, code)
		}
		if !confirmed {
			confirmed = nc.WaitFor(reAsked, 0)
			// Download preso de outra vez, ou o menu ainda não estava pronto: pede de novo.
			if !confirmed && (nc.WaitFor(rePending, 0) || time.Since(asked) > time.Minute) {
				if err := ask(); err != nil {
					return err
				}
				asked = time.Now()
			}
		}
		f := find(pattern)
		if f == "" {
			continue
		}
		size := fileSize(f)
		if size > 0 && size == last {
			d.logf("%s: demo baixada (%d MB)", code, size>>20)
			return move(f, dst)
		}
		last = size
	}
	return fmt.Errorf("a demo de %s não chegou em %s (partida velha demais ou sem demo?)", code, timeout)
}

// validCode confere o formato CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx, que vai para o console.
var reCode = regexp.MustCompile(`^CSGO(-[A-Za-z0-9]{5}){5}$`)

func validCode(c string) bool { return reCode.MatchString(c) }

func find(pattern string) string {
	m, _ := filepath.Glob(pattern)
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

// alphabet é o dicionário dos códigos de compartilhamento (sem I, O, g, l, 0 e 1).
const alphabet = "ABCDEFGHJKLMNOPQRSTUVWXYZabcdefhijkmnopqrstuvwxyz23456789"

// Decode abre o código de compartilhamento: id da partida, id do resultado (o "reservation id",
// que vai no nome da demo) e o token do servidor de replay.
func Decode(code string) (matchID, outcome uint64, token uint16, err error) {
	if !validCode(code) {
		return 0, 0, 0, fmt.Errorf("código de partida inválido: %q", code)
	}
	c := strings.ReplaceAll(strings.TrimPrefix(code, "CSGO-"), "-", "")
	n := new(big.Int)
	base := big.NewInt(int64(len(alphabet)))
	for i := len(c) - 1; i >= 0; i-- {
		k := strings.IndexByte(alphabet, c[i])
		if k < 0 {
			return 0, 0, 0, fmt.Errorf("código de partida inválido: %q", code)
		}
		n.Mul(n, base).Add(n, big.NewInt(int64(k)))
	}
	if n.BitLen() > 18*8 {
		return 0, 0, 0, fmt.Errorf("código de partida inválido: %q", code)
	}
	b := n.FillBytes(make([]byte, 18))
	return binary.LittleEndian.Uint64(b[0:8]), binary.LittleEndian.Uint64(b[8:16]), binary.LittleEndian.Uint16(b[16:18]), nil
}

func fileSize(p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return st.Size()
}

// move leva a demo para dst (copia se for outro disco) e apaga o .info que o jogo deixa junto.
func move(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	defer os.Remove(src + ".info")
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

func running() bool { return exec.Command("pgrep", "-x", "cs2").Run() == nil }

// quit fecha o CS2 e espera ele sair (até 20 s), matando se precisar.
func quit() {
	exec.Command("pkill", "-x", "cs2").Run()
	for i := 0; i < 20 && running(); i++ {
		time.Sleep(time.Second)
	}
	if running() {
		exec.Command("pkill", "-9", "-x", "cs2").Run()
		time.Sleep(2 * time.Second)
	}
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

// Name é o nome de arquivo da demo de um código (CSGO-AbCdE-... vira CSGO-AbCdE-....dem).
func Name(code string) string { return strings.TrimSpace(code) + ".dem" }
