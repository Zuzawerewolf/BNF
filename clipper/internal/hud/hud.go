// Package hud põe a HUD de campeonato (cs-hud, github.com/drweissbrot/cs-hud) nos clipes do
// quadro a quadro.
//
// Durante a gravação o CS2 manda o estado do jogo (GSI) para Capture, que marca cada post com o
// último quadro que o jogo salvou. Depois, Pick escolhe o estado de cada quadro de uma tomada,
// Render tira um print transparente da HUD para cada estado (cs-hud num Chrome sem janela), e o
// encode sobrepõe os prints no vídeo.
package hud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Post é um envio do GSI, com o quadro que o jogo tinha acabado de salvar.
type Post struct {
	Frame string          `json:"frame"` // nome do último jpg salvo ("" antes do primeiro)
	Body  json.RawMessage `json:"body"`
}

// Capture recebe o GSI do jogo enquanto ele grava.
type Capture struct {
	mu    sync.Mutex
	posts []Post
	frame func() string
	srv   *http.Server
	done  chan struct{}
}

// Listen abre o receptor em addr (o "uri" do gamestate_integration_*.cfg). frame diz o último
// quadro salvo; é chamada a cada post.
func Listen(addr string, frame func() string) (*Capture, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("abrindo o receptor do GSI em %s: %w", addr, err)
	}
	c := &Capture{frame: frame, done: make(chan struct{})}
	c.srv = &http.Server{Handler: c, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		c.srv.Serve(ln)
		close(c.done)
	}()
	return c, nil
}

func (c *Capture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "só POST", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil || !json.Valid(body) {
		http.Error(w, "GSI inválido", http.StatusBadRequest)
		return
	}
	f := c.frame()
	c.mu.Lock()
	c.posts = append(c.posts, Post{Frame: f, Body: body})
	c.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// Close fecha o receptor e devolve o que chegou, na ordem.
func (c *Capture) Close() []Post {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c.srv.Shutdown(ctx)
	<-c.done
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.posts
}

// Pick escolhe o estado de cada quadro de uma tomada. frames são os jpgs da tomada em ordem e
// prefix o começo do nome deles. Cada quadro fica com o último post marcado com ele ou com um
// quadro anterior da mesma tomada; os quadros antes do primeiro post da tomada ficam com o
// primeiro. Para não tirar um print por quadro, o estado só troca a cada every quadros.
//
// Devolve os estados escolhidos (sem repetir) e, para cada quadro, o índice do estado dele. Sem
// post nenhum da tomada devolve nil.
func Pick(posts []Post, prefix string, frames []string, every int) ([]json.RawMessage, []int) {
	if every < 1 {
		every = 1
	}
	var mine []Post
	for _, p := range posts {
		if strings.HasPrefix(p.Frame, prefix) {
			mine = append(mine, p)
		}
	}
	if len(mine) == 0 || len(frames) == 0 {
		return nil, nil
	}
	var states []json.RawMessage
	idx := make([]int, len(frames))
	j, cur := 0, -1 // j: próximo post a olhar; cur: post do estado atual
	for i, f := range frames {
		for j < len(mine) && mine[j].Frame <= f {
			j++
		}
		want := max(j-1, 0)
		if cur < 0 || (i%every == 0 && want != cur && !bytes.Equal(mine[want].Body, mine[cur].Body)) {
			cur = want
			states = append(states, mine[cur].Body)
		}
		idx[i] = len(states) - 1
	}
	return states, idx
}

// Renderer tira os prints da HUD.
type Renderer struct {
	Node   string // padrão "node"
	CSHUD  string // pasta do cs-hud (com node_modules)
	Script string // render.mjs
	Port   int    // porta do cs-hud enquanto renderiza (padrão 31983)
	Log    func(format string, args ...any)
}

// Render sobe o cs-hud, tira um print de cada estado em dir (00001.png, 00002.png...) e
// derruba o cs-hud.
func (r *Renderer) Render(ctx context.Context, states []json.RawMessage, dir string) error {
	if len(states) == 0 {
		return nil
	}
	node := r.Node
	if node == "" {
		node = "node"
	}
	port := r.Port
	if port == 0 {
		port = 31983
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	list := filepath.Join(dir, "estados.jsonl")
	var b bytes.Buffer
	for _, s := range states {
		var one bytes.Buffer
		if err := json.Compact(&one, s); err != nil {
			return err
		}
		b.Write(one.Bytes())
		b.WriteByte('\n')
	}
	if err := os.WriteFile(list, b.Bytes(), 0o644); err != nil {
		return err
	}

	srv := exec.CommandContext(ctx, node, ".")
	srv.Dir = r.CSHUD
	srv.Env = append(os.Environ(), "PORT="+strconv.Itoa(port))
	var srvOut bytes.Buffer
	srv.Stdout, srv.Stderr = &srvOut, &srvOut
	if err := srv.Start(); err != nil {
		return fmt.Errorf("subindo o cs-hud: %w", err)
	}
	defer func() {
		srv.Process.Kill()
		srv.Wait()
	}()
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	if err := waitUp(ctx, base+"/hud", 20*time.Second); err != nil {
		return fmt.Errorf("o cs-hud não subiu: %w: %s", err, tail(srvOut.String()))
	}
	start := time.Now()
	out, err := exec.CommandContext(ctx, node, r.Script, base, list, dir).CombinedOutput()
	if err != nil {
		return fmt.Errorf("render.mjs: %v: %s", err, tail(string(out)))
	}
	if r.Log != nil {
		r.Log("HUD: %d prints em %s", len(states), time.Since(start).Round(time.Second))
	}
	return nil
}

// Image é o print do estado i (começando em 0) feito por Render.
func Image(dir string, i int) string { return filepath.Join(dir, fmt.Sprintf("%05d.png", i+1)) }

func waitUp(ctx context.Context, url string, d time.Duration) error {
	end := time.Now().Add(d)
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			res.Body.Close()
			return nil
		}
		if time.Now().After(end) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 800 {
		s = "…" + s[len(s)-800:]
	}
	return s
}

// ErrNoPosts é quando o jogo não mandou GSI nenhum: falta o gamestate_integration_*.cfg na
// pasta cfg do jogo, ou o uri dele não bate com o receptor.
var ErrNoPosts = errors.New("o CS2 não mandou nenhum GSI (veja o gamestate_integration_bnf.cfg)")
