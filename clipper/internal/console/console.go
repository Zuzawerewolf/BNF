// Package console manda comandos para o console do CS2 que está tocando a demo.
//
// Há dois jeitos, e o gravador escolhe um na configuração:
//
//   - VConsole: o CS2 aberto com -tools (ou com o vconsole ligado) escuta TCP na porta 29000,
//     o mesmo canal que o VConsole2 da Valve usa. Cada comando vai num pacote "CMND".
//   - Tecla: escreve os comandos em cfg/bnf_cmd.cfg e aperta, com o xdotool, uma tecla que o
//     bnf_clipper.cfg liga a "exec bnf_cmd". Mais lento, mas funciona sem -tools.
package console

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Console interface {
	// Send manda os comandos em ordem. Comandos com quebra de linha ou ; escondido são recusados.
	Send(cmds ...string) error
	Close() error
}

// ErrBadCommand é um comando com caractere que poderia emendar outro comando.
var ErrBadCommand = errors.New("console: comando com caractere proibido")

func check(cmd string) error {
	if cmd == "" || strings.ContainsAny(cmd, "\r\n\x00") {
		return fmt.Errorf("%w: %q", ErrBadCommand, cmd)
	}
	return nil
}

// --- VConsole ---

const headerLen = 12

// DefaultVersion é a versão do protocolo quando o jogo ainda não mandou nenhum pacote.
const DefaultVersion uint32 = 0x00D20000

type VConsole struct {
	conn    net.Conn
	mu      sync.Mutex
	version uint32
	verOK   chan struct{}
	once    sync.Once
	// Output recebe as linhas de log que o jogo manda (pacotes PRNT), se não for nil.
	Output func(line string)
}

// DialVConsole conecta no console do jogo (em geral 127.0.0.1:29000), tentando até timeout
// porque o jogo demora a abrir a porta.
func DialVConsole(addr string, timeout time.Duration) (*VConsole, error) {
	deadline := time.Now().Add(timeout)
	var conn net.Conn
	var err error
	for {
		conn, err = net.DialTimeout("tcp", addr, 2*time.Second)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("console: sem vconsole em %s: %w", addr, err)
		}
		time.Sleep(time.Second)
	}
	v := &VConsole{conn: conn, version: DefaultVersion, verOK: make(chan struct{})}
	go v.read()
	// Espera um pouco o primeiro pacote do jogo para copiar a versão dele.
	select {
	case <-v.verOK:
	case <-time.After(3 * time.Second):
	}
	return v, nil
}

func (v *VConsole) read() {
	defer v.once.Do(func() { close(v.verOK) })
	hdr := make([]byte, headerLen)
	for {
		if _, err := io.ReadFull(v.conn, hdr); err != nil {
			return
		}
		ver := binary.BigEndian.Uint32(hdr[4:8])
		n := int(binary.BigEndian.Uint16(hdr[8:10]))
		v.mu.Lock()
		v.version = ver
		v.mu.Unlock()
		v.once.Do(func() { close(v.verOK) })
		if n < headerLen {
			return
		}
		body := make([]byte, n-headerLen)
		if _, err := io.ReadFull(v.conn, body); err != nil {
			return
		}
		if string(hdr[:4]) == "PRNT" && v.Output != nil {
			// PRNT: 4 bytes de canal + 24 de metadados, depois o texto terminado em NUL.
			if len(body) > 28 {
				txt := strings.TrimRight(string(body[28:]), "\x00\n")
				for _, line := range strings.Split(txt, "\n") {
					v.Output(line)
				}
			}
		}
	}
}

// Packet monta um pacote CMND.
func Packet(version uint32, cmd string) []byte {
	n := headerLen + len(cmd) + 1
	b := make([]byte, n)
	copy(b, "CMND")
	binary.BigEndian.PutUint32(b[4:], version)
	binary.BigEndian.PutUint16(b[8:], uint16(n))
	binary.BigEndian.PutUint16(b[10:], 0)
	copy(b[headerLen:], cmd)
	return b
}

func (v *VConsole) Send(cmds ...string) error {
	for _, c := range cmds {
		if err := check(c); err != nil {
			return err
		}
		if len(c) > 4000 {
			return fmt.Errorf("%w: comprido demais", ErrBadCommand)
		}
	}
	v.mu.Lock()
	ver := v.version
	v.mu.Unlock()
	for _, c := range cmds {
		v.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := v.conn.Write(Packet(ver, c)); err != nil {
			return fmt.Errorf("console: %w", err)
		}
	}
	return nil
}

func (v *VConsole) Close() error { return v.conn.Close() }

// --- Netcon ---

// Netcon é o console de texto do CS2 aberto com -netconport <porta>: cada comando é uma linha.
// No Linux é o caminho que funciona: o VConsole (porta 29000) só aceita comando com -tools, e o
// -tools não abre no Linux (falta a libmodtools.so).
type Netcon struct {
	conn net.Conn
	mu   sync.Mutex
	// Output recebe o que o jogo responde, linha a linha, se não for nil.
	Output func(line string)

	bufMu sync.Mutex
	buf   []byte // o que o jogo escreveu desde o último Drain, para o WaitFor
}

// Waiter é um console que lê o que o jogo escreve. Com ele o gravador espera o jogo confirmar
// ("received full update", "Demo Skipping finished at tick N") em vez de chutar um tempo.
type Waiter interface {
	// Drain descarta o que o jogo já escreveu.
	Drain()
	// WaitFor espera uma linha que case com re. Devolve false se o tempo acabar.
	WaitFor(re *regexp.Regexp, timeout time.Duration) bool
}

const maxBuf = 1 << 20

func (n *Netcon) Drain() {
	n.bufMu.Lock()
	n.buf = n.buf[:0]
	n.bufMu.Unlock()
}

func (n *Netcon) WaitFor(re *regexp.Regexp, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		n.bufMu.Lock()
		loc := re.FindIndex(n.buf)
		if loc != nil {
			n.buf = append(n.buf[:0], n.buf[loc[1]:]...)
		}
		n.bufMu.Unlock()
		if loc != nil {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// DialNetcon conecta no netcon (em geral 127.0.0.1:29001), tentando até timeout porque o jogo
// demora a abrir a porta.
func DialNetcon(addr string, timeout time.Duration) (*Netcon, error) {
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err == nil {
			n := &Netcon{conn: conn}
			go n.read()
			return n, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("console: sem netcon em %s: %w", addr, err)
		}
		time.Sleep(time.Second)
	}
}

// read esvazia o que o jogo manda de volta, para o buffer do socket não encher.
func (n *Netcon) read() {
	buf := make([]byte, 32<<10)
	var rest string
	for {
		k, err := n.conn.Read(buf)
		if k > 0 {
			n.bufMu.Lock()
			n.buf = append(n.buf, buf[:k]...)
			if len(n.buf) > maxBuf {
				n.buf = append(n.buf[:0], n.buf[len(n.buf)-maxBuf/2:]...)
			}
			n.bufMu.Unlock()
		}
		if k > 0 && n.Output != nil {
			rest += string(buf[:k])
			for {
				i := strings.IndexByte(rest, '\n')
				if i < 0 {
					break
				}
				n.Output(strings.TrimRight(rest[:i], "\r"))
				rest = rest[i+1:]
			}
		}
		if err != nil {
			return
		}
	}
}

func (n *Netcon) Send(cmds ...string) error {
	var b strings.Builder
	for _, c := range cmds {
		if err := check(c); err != nil {
			return err
		}
		b.WriteString(c)
		b.WriteByte('\n')
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(n.conn, b.String()); err != nil {
		return fmt.Errorf("console: %w", err)
	}
	return nil
}

func (n *Netcon) Close() error { return n.conn.Close() }

// --- Tecla ---

type Keybind struct {
	// CfgDir é a pasta cfg do CS2 (…/game/csgo/cfg).
	CfgDir string
	// Key é a tecla do xdotool ligada a "exec bnf_cmd" (padrão F13: não existe no teclado).
	Key string
	// Display é o DISPLAY do X onde o jogo roda.
	Display string
	// Gap é a espera depois de cada tecla para o jogo ler o arquivo antes do próximo.
	Gap time.Duration
	// Run troca o xdotool nos testes.
	Run func(args ...string) error

	mu sync.Mutex
}

func (k *Keybind) Send(cmds ...string) error {
	if len(cmds) == 0 {
		return nil
	}
	for _, c := range cmds {
		if err := check(c); err != nil {
			return err
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	dst := filepath.Join(k.CfgDir, "bnf_cmd.cfg")
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(cmds, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	key := k.Key
	if key == "" {
		key = "F13"
	}
	run := k.Run
	if run == nil {
		run = func(args ...string) error {
			cmd := exec.Command("xdotool", args...)
			if k.Display != "" {
				cmd.Env = append(os.Environ(), "DISPLAY="+k.Display)
			}
			out, err := cmd.CombinedOutput()
			if err != nil {
				return fmt.Errorf("xdotool: %v: %s", err, strings.TrimSpace(string(out)))
			}
			return nil
		}
	}
	if err := run("key", "--clearmodifiers", key); err != nil {
		return err
	}
	gap := k.Gap
	if gap <= 0 {
		gap = 120 * time.Millisecond
	}
	time.Sleep(gap)
	return nil
}

func (k *Keybind) Close() error { return nil }

// Log guarda os comandos num arquivo em vez de mandar ao jogo (modo ensaio: --dry-run).
type Log struct {
	W  io.Writer
	mu sync.Mutex
}

func (l *Log) Send(cmds ...string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range cmds {
		if err := check(c); err != nil {
			return err
		}
		fmt.Fprintln(l.W, c)
	}
	return nil
}

func (l *Log) Close() error { return nil }
