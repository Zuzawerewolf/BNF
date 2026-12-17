// Package clipper é o lado do site do gravador de clipes: guarda os códigos que cada um
// da matilha passa pela bot para o gravador achar as demos das partidas (DATA_DIR/demos.json).
//
// O gravador (o módulo clipper/ deste repositório, que roda numa máquina Linux com GPU)
// lê esses códigos pela API /api/clipper, acha as partidas novas pela Steam Web API, baixa a
// demo, grava os lances no CS2 e manda o vídeo de volta. Os vídeos viram clipes do subs, com
// Source "bnf", e aparecem na página Clips como os mandados à mão.
//
// O código de autenticação deixa ler o histórico de partidas de quem passou, por isso o
// arquivo é 0600, nunca aparece no site e só sai pela API com o token do gravador.
package clipper

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Code é o que alguém passou pela bot: o código de autenticação do histórico de partidas e o
// código da última partida que o gravador já conhece (o próximo é pedido a partir dele).
type Code struct {
	Steam64 string    `json:"steam64"`
	Auth    string    `json:"auth"`
	Known   string    `json:"known"`
	By      int64     `json:"by,omitempty"`
	At      time.Time `json:"at"`
	// Broken é a última recusa da Steam (código trocado ou apagado). Fica até a pessoa mandar
	// um código novo; o gravador pula quem está assim.
	Broken string `json:"broken,omitempty"`
}

var (
	// AuthPattern é o código de autenticação da Steam: AAAA-AAAAA-AAAA.
	AuthPattern = regexp.MustCompile(`^[A-Za-z0-9]{4}-[A-Za-z0-9]{5}-[A-Za-z0-9]{4}$`)
	// SharePattern é o código de compartilhamento de partida (CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx),
	// no alfabeto da Valve, sem 0, 1, I, O, g e l.
	SharePattern = regexp.MustCompile(`^CSGO(-[ABCDEFGHJKLMNOPQRSTUVWXYZabcdefhijkmnopqrstuvwxyz23456789]{5}){5}$`)
	steam64      = regexp.MustCompile(`^7656119\d{10}$`)

	ErrUnreadable = errors.New("demos.json ilegível: conserte ou apague o arquivo (a cópia ficou em demos.json.bak)")
	ErrBadAuth    = errors.New("código de autenticação inválido")
	ErrBadShare   = errors.New("código de partida inválido")
	ErrBadSteam   = errors.New("steam64 inválido")
)

// Codes guarda os códigos em DATA_DIR/demos.json. As duas instâncias da troca de versão
// escrevem (a bot na líder, a API em qualquer uma), então toda escrita relê o arquivo antes.
type Codes struct {
	path string

	mu   sync.Mutex
	m    map[string]Code
	info os.FileInfo
	bad  bool
}

// Open lê o arquivo se existir. Arquivo ilegível devolve erro e uma lista vazia, só de leitura.
func Open(path string) (*Codes, error) {
	c := &Codes{path: path, m: map[string]Code{}}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c, c.loadLocked(false)
}

func (c *Codes) loadLocked(force bool) error {
	st, err := os.Stat(c.path)
	if errors.Is(err, os.ErrNotExist) {
		c.m, c.info, c.bad = map[string]Code{}, nil, false
		return nil
	}
	if err != nil {
		return err
	}
	if !force && !c.bad && c.info != nil && os.SameFile(c.info, st) && c.info.ModTime().Equal(st.ModTime()) && c.info.Size() == st.Size() {
		return nil
	}
	raw, err := os.ReadFile(c.path)
	if err == nil {
		var list []Code
		if err = json.Unmarshal(raw, &list); err == nil {
			m := make(map[string]Code, len(list))
			for _, x := range list {
				if steam64.MatchString(x.Steam64) && AuthPattern.MatchString(x.Auth) && SharePattern.MatchString(x.Known) {
					m[x.Steam64] = x
				}
			}
			c.m, c.info, c.bad = m, st, false
			return nil
		}
		_ = os.WriteFile(c.path+".bak", raw, 0o600)
	}
	c.bad = true
	return fmt.Errorf("lendo %s: %w", c.path, err)
}

// List devolve os códigos em ordem de steam64. Relê o arquivo se ele mudou.
func (c *Codes) List() []Code {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.loadLocked(false)
	out := make([]Code, 0, len(c.m))
	for _, x := range c.m {
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Steam64 < out[j].Steam64 })
	return out
}

// Get devolve o código de alguém.
func (c *Codes) Get(steam string) (Code, bool) {
	if c == nil {
		return Code{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.loadLocked(false)
	x, ok := c.m[steam]
	return x, ok
}

// Set guarda (ou troca) os códigos de alguém. Limpa a recusa anterior da Steam.
func (c *Codes) Set(steam, auth, known string, by int64, now time.Time) error {
	auth, known = strings.TrimSpace(auth), strings.TrimSpace(known)
	if !steam64.MatchString(steam) {
		return ErrBadSteam
	}
	if !AuthPattern.MatchString(auth) {
		return ErrBadAuth
	}
	if !SharePattern.MatchString(known) {
		return ErrBadShare
	}
	return c.change(func(m map[string]Code) bool {
		m[steam] = Code{Steam64: steam, Auth: strings.ToUpper(auth), Known: known, By: by, At: now.UTC()}
		return true
	})
}

// Advance anota a partida mais nova que o gravador já pegou. Só anda para a frente: o
// gravador manda o código que veio depois do que ele tinha (from), e um envio atrasado de
// outro ciclo não volta o código.
func (c *Codes) Advance(steam, from, to string) (bool, error) {
	if !SharePattern.MatchString(to) {
		return false, ErrBadShare
	}
	moved := false
	err := c.change(func(m map[string]Code) bool {
		x, ok := m[steam]
		if !ok || x.Known != from || from == to {
			return false
		}
		x.Known, x.Broken = to, ""
		m[steam] = x
		moved = true
		return true
	})
	return moved, err
}

// MarkBroken anota a recusa da Steam para o código de alguém (auth trocado, código velho demais).
func (c *Codes) MarkBroken(steam, reason string) error {
	reason = strings.TrimSpace(reason)
	if len(reason) > 200 {
		reason = reason[:200]
	}
	return c.change(func(m map[string]Code) bool {
		x, ok := m[steam]
		if !ok || x.Broken == reason {
			return false
		}
		x.Broken = reason
		m[steam] = x
		return true
	})
}

// Delete tira os códigos de alguém. Devolve false se não havia.
func (c *Codes) Delete(steam string) (bool, error) {
	had := false
	err := c.change(func(m map[string]Code) bool {
		_, had = m[steam]
		delete(m, steam)
		return had
	})
	return had, err
}

// change relê o arquivo, aplica fn numa cópia e grava se fn disse que mudou.
func (c *Codes) change(fn func(m map[string]Code) bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.loadLocked(true); err != nil {
		return ErrUnreadable
	}
	next := make(map[string]Code, len(c.m)+1)
	for k, v := range c.m {
		next[k] = v
	}
	if !fn(next) {
		return nil
	}
	if err := c.saveLocked(next); err != nil {
		return err
	}
	c.m = next
	return nil
}

func (c *Codes) saveLocked(m map[string]Code) error {
	list := make([]Code, 0, len(m))
	for _, x := range m {
		list = append(list, x)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Steam64 < list[j].Steam64 })
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, c.path); err != nil {
		return err
	}
	if st, err := os.Stat(c.path); err == nil {
		c.info = st
	}
	return nil
}
