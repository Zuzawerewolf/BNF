// Package gc troca o código de partida pelo link da demo, falando com o gc/resolve.js (Node),
// que fica logado no Game Coordinator do CS2 com a conta do gravador. O processo do Node sobe
// no primeiro pedido e é refeito se cair.
package gc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Result é a partida que o GC devolveu.
type Result struct {
	URL       string    // .dem.bz2 no replay da Valve
	MatchID   string    // id da partida no GC
	MatchTime time.Time // quando a partida começou
}

// ErrNoDemo é a partida sem demo (velha demais ou não gravada). Não adianta tentar de novo.
var ErrNoDemo = errors.New("a partida não tem demo")

// ErrNotYet é a demo que não chegou a tempo. A Valve às vezes demora para soltar a demo: a
// partida volta para a fila e tenta de novo.
var ErrNotYet = errors.New("a demo ainda não chegou")

type Resolver struct {
	// Cmd é o comando que sobe o resolvedor, por exemplo ["node", "/opt/bnf-clipper/gc/resolve.js"].
	Cmd []string
	// Env vai para o processo além do ambiente atual (BNF_GC_TOKEN_FILE=...).
	Env []string
	// Ready é quanto esperar o GC conectar.
	Ready time.Duration
	Log   func(format string, args ...any)

	mu     sync.Mutex
	proc   *exec.Cmd
	stdin  io.WriteCloser
	lines  chan []byte
	nextID int
}

func (r *Resolver) logf(format string, args ...any) {
	if r.Log != nil {
		r.Log(format, args...)
	}
}

func (r *Resolver) start(ctx context.Context) error {
	if len(r.Cmd) == 0 {
		return errors.New("gc: comando vazio")
	}
	cmd := exec.Command(r.Cmd[0], r.Cmd[1:]...)
	cmd.Env = append(os.Environ(), r.Env...)
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("gc: subindo %s: %w", r.Cmd[0], err)
	}
	lines := make(chan []byte, 16)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			lines <- append([]byte(nil), sc.Bytes()...)
		}
		close(lines)
		cmd.Wait()
	}()
	r.proc, r.stdin, r.lines = cmd, stdin, lines
	wait := r.Ready
	if wait <= 0 {
		wait = 2 * time.Minute
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			r.stop()
			return ctx.Err()
		case <-timer.C:
			r.stop()
			return errors.New("gc: o Game Coordinator não conectou a tempo")
		case line, ok := <-lines:
			if !ok {
				r.stop()
				return errors.New("gc: o resolvedor saiu antes de conectar (confira o token da conta do gravador)")
			}
			var msg struct{ Ready bool }
			if json.Unmarshal(line, &msg) == nil && msg.Ready {
				r.logf("gc conectado")
				return nil
			}
		}
	}
}

func (r *Resolver) stop() {
	if r.stdin != nil {
		r.stdin.Close()
	}
	if r.proc != nil && r.proc.Process != nil {
		r.proc.Process.Kill()
	}
	r.proc, r.stdin, r.lines = nil, nil, nil
}

// Close derruba o processo do Node.
func (r *Resolver) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stop()
}

// Resolve pede o link da demo de um código de partida.
func (r *Resolver) Resolve(ctx context.Context, code string) (Result, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.proc == nil {
		if err := r.start(ctx); err != nil {
			return Result{}, err
		}
	}
	r.nextID++
	id := r.nextID
	req, _ := json.Marshal(map[string]any{"id": id, "code": code})
	if _, err := r.stdin.Write(append(req, '\n')); err != nil {
		r.stop()
		return Result{}, fmt.Errorf("gc: o resolvedor caiu: %w", err)
	}
	timer := time.NewTimer(45 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-timer.C:
			r.stop()
			return Result{}, errors.New("gc: sem resposta em 45 s")
		case line, ok := <-r.lines:
			if !ok {
				r.stop()
				return Result{}, errors.New("gc: o resolvedor caiu")
			}
			var msg struct {
				ID        int    `json:"id"`
				URL       string `json:"url"`
				MatchID   string `json:"matchid"`
				MatchTime int64  `json:"matchtime"`
				Error     string `json:"error"`
				Ready     bool   `json:"ready"`
			}
			if json.Unmarshal(line, &msg) != nil || msg.ID != id {
				continue
			}
			if msg.Error != "" {
				if msg.URL == "" && (strings.Contains(msg.Error, "não tem demo") || strings.Contains(msg.Error, "não achou")) {
					return Result{}, fmt.Errorf("%w: %s", ErrNoDemo, msg.Error)
				}
				return Result{}, errors.New("gc: " + msg.Error)
			}
			res := Result{URL: msg.URL, MatchID: msg.MatchID}
			if msg.MatchTime > 0 {
				res.MatchTime = time.Unix(msg.MatchTime, 0).UTC()
			}
			return res, nil
		}
	}
}
