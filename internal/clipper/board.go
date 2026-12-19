package clipper

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Board é o quadro do gravador: a fila e o histórico que ele manda pela API a cada volta
// (DATA_DIR/gravador.json) e as partidas antigas que alguém pediu pela bot
// (DATA_DIR/pedidos.json). Fica em arquivo porque a API e a bot podem estar em instâncias
// diferentes durante a troca de versão.
type Board struct {
	dir string
	mu  sync.Mutex
}

// Status é o que o gravador manda: a fila (a primeira é a que está gravando, se Current), as
// últimas partidas feitas e quanto uma partida leva em média.
type Status struct {
	At      time.Time  `json:"at"`
	Busy    string     `json:"busy,omitempty"` // por que a máquina está ocupada; vazio se livre
	AvgSecs float64    `json:"avg_secs,omitempty"`
	Current string     `json:"current,omitempty"` // código gravando agora
	Queue   []QueueJob `json:"queue"`
	History []DoneJob  `json:"history"`
	// Job é o que o gravador está fazendo agora (a barra de progresso) e RenderSecs, quanto
	// um lance pedido leva em média.
	Job        *Progress `json:"job,omitempty"`
	RenderSecs float64   `json:"render_secs,omitempty"`
}

// Progress é a etapa do que está sendo gravado: baixando, lendo, abrindo, gravando, enviando.
type Progress struct {
	Key   string  `json:"key,omitempty"`
	Code  string  `json:"code"`
	Stage string  `json:"stage"`
	Pct   float64 `json:"pct"`
}

type QueueJob struct {
	Code    string    `json:"code"`
	Steam64 string    `json:"steam64"`
	Found   time.Time `json:"found"`
	Tries   int       `json:"tries,omitempty"`
	LastErr string    `json:"last_err,omitempty"`
}

type DoneJob struct {
	Code    string    `json:"code"`
	Steam64 string    `json:"steam64"`
	At      time.Time `json:"at"`
	Clips   int       `json:"clips"`
	Failed  bool      `json:"failed,omitempty"`
}

// Request é uma partida que alguém pediu pela bot (/gravar), pelo código dela.
type Request struct {
	Steam64 string    `json:"steam64"`
	Code    string    `json:"code"`
	At      time.Time `json:"at"`
}

// DefaultAvg é a média por partida antes do gravador medir: baixar a demo, abrir o CS2,
// gravar e mandar o melhor lance.
const DefaultAvg = 6 * time.Minute

// MaxRequests é quantas partidas pedidas cada um pode ter esperando.
const MaxRequests = 5

var (
	ErrTooMany = errors.New("já tem partidas demais pedidas")
	ErrDone    = errors.New("essa partida já foi gravada")
)

func OpenBoard(dir string) *Board { return &Board{dir: dir} }

func (b *Board) statusPath() string   { return filepath.Join(b.dir, "gravador.json") }
func (b *Board) requestsPath() string { return filepath.Join(b.dir, "pedidos.json") }

// SetStatus guarda o que o gravador mandou e tira dos pedidos o que ele já pegou.
func (b *Board) SetStatus(st Status) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := writeJSON(b.statusPath(), st); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, j := range st.Queue {
		seen[j.Code] = true
	}
	for _, j := range st.History {
		seen[j.Code] = true
	}
	reqs := b.requestsLocked()
	kept := reqs[:0]
	for _, r := range reqs {
		if !seen[r.Code] {
			kept = append(kept, r)
		}
	}
	if len(kept) == len(reqs) {
		return nil
	}
	return writeJSON(b.requestsPath(), kept)
}

// Status é o último que o gravador mandou; false se ele nunca mandou.
func (b *Board) Status() (Status, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var st Status
	raw, err := os.ReadFile(b.statusPath())
	if err != nil || json.Unmarshal(raw, &st) != nil {
		return Status{}, false
	}
	return st, true
}

// Requests são os pedidos que o gravador ainda não pegou.
func (b *Board) Requests() []Request {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.requestsLocked()
}

func (b *Board) requestsLocked() []Request {
	var out []Request
	raw, err := os.ReadFile(b.requestsPath())
	if err == nil {
		json.Unmarshal(raw, &out)
	}
	return out
}

// Request pede uma partida antiga. Devolve false se ela já estava pedida ou na fila.
func (b *Board) Request(steam, code string, now time.Time) (bool, error) {
	if !SharePattern.MatchString(code) {
		return false, ErrBadShare
	}
	if !steam64.MatchString(steam) {
		return false, ErrBadSteam
	}
	st, _ := b.Status()
	for _, j := range st.Queue {
		if j.Code == code {
			return false, nil
		}
	}
	for _, j := range st.History {
		if j.Code == code && !j.Failed {
			return false, ErrDone
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	reqs := b.requestsLocked()
	mine := 0
	for _, r := range reqs {
		if r.Code == code {
			return false, nil
		}
		if r.Steam64 == steam {
			mine++
		}
	}
	if mine >= MaxRequests {
		return false, ErrTooMany
	}
	return true, writeJSON(b.requestsPath(), append(reqs, Request{Steam64: steam, Code: code, At: now}))
}

// Avg é a média por partida que o gravador mediu, ou DefaultAvg.
func (s Status) Avg() time.Duration {
	if s.AvgSecs <= 0 {
		return DefaultAvg
	}
	return time.Duration(s.AvgSecs * float64(time.Second))
}

// Wait é a posição da partida na fila (0 é a que está gravando ou a primeira) e uma estimativa
// de quando o clipe fica pronto. false se ela não está na fila.
func (s Status) Wait(code string) (int, time.Duration, bool) {
	avg := s.Avg()
	for i, j := range s.Queue {
		if j.Code != code {
			continue
		}
		eta := time.Duration(i+1) * avg
		if s.Current != "" && i == 0 {
			eta = avg / 2
		} else if s.Current != "" {
			eta = avg/2 + time.Duration(i)*avg
		}
		return i, eta, true
	}
	return 0, 0, false
}

func writeJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
