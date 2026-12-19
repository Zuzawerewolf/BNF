package runner

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/bnfapi"
)

// Job é uma partida esperando gravação.
type Job struct {
	Code    string    `json:"code"`    // CSGO-...
	Steam64 string    `json:"steam64"` // quem trouxe o código
	Found   time.Time `json:"found"`
	Tries   int       `json:"tries,omitempty"`
	Next    time.Time `json:"next,omitzero"` // não tentar antes disso
	LastErr string    `json:"last_err,omitempty"`
}

// State fica em work/state.json: a fila, as partidas já feitas e os clipes já mandados, para o
// gravador não repetir nada depois de reiniciar.
type State struct {
	Queue []Job                `json:"queue"`
	Done  map[string]time.Time `json:"done"`  // código -> quando terminou (gravou ou desistiu)
	Clips map[string]string    `json:"clips"` // chave do lance -> link no site
	// History são as últimas partidas feitas, para o /fila da bot; AvgSecs é quanto uma
	// partida leva em média (baixar, gravar e mandar).
	History []bnfapi.DoneJob `json:"history,omitempty"`
	AvgSecs float64          `json:"avg_secs,omitempty"`
	// RenderSecs é a média de um lance pedido; Cataloged, as partidas com catálogo já mandado.
	RenderSecs float64              `json:"render_secs,omitempty"`
	Cataloged  map[string]time.Time `json:"cataloged,omitempty"`

	path string
	mu   sync.Mutex
}

// Keep é quanto lembrar das partidas feitas.
const Keep = 60 * 24 * time.Hour

func OpenState(path string) (*State, error) {
	s := &State{path: path, Done: map[string]time.Time{}, Clips: map[string]string{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		// Não sobrescreve um estado ilegível: guarda de lado e começa limpo.
		os.Rename(path, path+".bak")
		s.Queue, s.Done, s.Clips = nil, map[string]time.Time{}, map[string]string{}
	}
	if s.Done == nil {
		s.Done = map[string]time.Time{}
	}
	if s.Clips == nil {
		s.Clips = map[string]string{}
	}
	return s, nil
}

func (s *State) save() error {
	cut := time.Now().Add(-Keep)
	for k, t := range s.Done {
		if t.Before(cut) {
			delete(s.Done, k)
		}
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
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
	return os.Rename(tmp, s.path)
}

// Enqueue põe o código na fila se ele é novo. Devolve se entrou.
func (s *State) Enqueue(code, steam64 string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.Done[code]; ok {
		return false, nil
	}
	for _, j := range s.Queue {
		if j.Code == code {
			return false, nil
		}
	}
	s.Queue = append(s.Queue, Job{Code: code, Steam64: steam64, Found: now})
	return true, s.save()
}

// Ready devolve o primeiro trabalho que já pode ser tentado.
func (s *State) Ready(now time.Time) (Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.Queue {
		if !j.Next.After(now) {
			return j, true
		}
	}
	return Job{}, false
}

// Finish tira o código da fila e marca como feito.
func (s *State) Finish(code string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop(code)
	s.Done[code] = now
	return s.save()
}

func (s *State) drop(code string) {
	q := s.Queue[:0]
	for _, j := range s.Queue {
		if j.Code != code {
			q = append(q, j)
		}
	}
	s.Queue = q
}

// Fail conta uma tentativa falha e adia o trabalho. Depois de max tentativas, desiste.
func (s *State) Fail(code string, err error, now time.Time, max int) (gaveUp bool, _ error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.Queue {
		j := &s.Queue[i]
		if j.Code != code {
			continue
		}
		j.Tries++
		j.LastErr = err.Error()
		if j.Tries >= max {
			s.drop(code)
			s.Done[code] = now
			return true, s.save()
		}
		wait := time.Duration(1<<min(j.Tries, 6)) * 5 * time.Minute
		j.Next = now.Add(min(wait, 6*time.Hour))
		return false, s.save()
	}
	return false, nil
}

// Wait adia o trabalho por wait sem contar tentativa (a demo ainda não saiu). Se a partida
// está na fila há maxAge ou mais, desiste.
func (s *State) Wait(code string, err error, now time.Time, wait, maxAge time.Duration) (gaveUp bool, _ error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.Queue {
		j := &s.Queue[i]
		if j.Code != code {
			continue
		}
		j.LastErr = err.Error()
		if j.Found.IsZero() {
			j.Found = now
		}
		if now.Sub(j.Found) >= maxAge {
			s.drop(code)
			s.Done[code] = now
			return true, s.save()
		}
		j.Next = now.Add(wait)
		return false, s.save()
	}
	return false, nil
}

// Clip lembra que um lance já foi para o site.
func (s *State) Clip(key, url string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Clips[key] = url
	return s.save()
}

func (s *State) HasClip(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.Clips[key]
	return ok
}

func (s *State) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.Queue)
}

// historyMax é quantas partidas feitas o quadro mostra.
const historyMax = 40

// Note anota uma partida terminada no histórico e, se gravou, entra na média de tempo.
func (s *State) Note(code, steam64 string, clips int, failed bool, took time.Duration, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.History = append([]bnfapi.DoneJob{{Code: code, Steam64: steam64, At: now, Clips: clips, Failed: failed}}, s.History...)
	if len(s.History) > historyMax {
		s.History = s.History[:historyMax]
	}
	if !failed && clips > 0 && took > 0 {
		secs := took.Seconds()
		if s.AvgSecs <= 0 {
			s.AvgSecs = secs
		} else {
			s.AvgSecs = 0.7*s.AvgSecs + 0.3*secs
		}
	}
	return s.save()
}

// Board monta o quadro para o site.
func (s *State) Board(current, busy string) bnfapi.Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := bnfapi.Status{Busy: busy, AvgSecs: s.AvgSecs, RenderSecs: s.RenderSecs, Current: current, Queue: []bnfapi.QueueJob{}, History: append([]bnfapi.DoneJob{}, s.History...)}
	if current != "" {
		for _, j := range s.Queue {
			if j.Code == current {
				st.Queue = append(st.Queue, bnfapi.QueueJob{Code: j.Code, Steam64: j.Steam64, Found: j.Found, Tries: j.Tries, LastErr: j.LastErr})
			}
		}
	}
	for _, j := range s.Queue {
		if j.Code != current {
			st.Queue = append(st.Queue, bnfapi.QueueJob{Code: j.Code, Steam64: j.Steam64, Found: j.Found, Tries: j.Tries, LastErr: j.LastErr})
		}
	}
	return st
}

// DefaultRender é quanto um lance pedido leva antes de medir: abrir a demo no CS2, gravar
// quadro a quadro e mandar.
const DefaultRender = 5 * time.Minute

// Render anota quanto um lance pedido levou, na média móvel.
func (s *State) Render(took time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if secs := took.Seconds(); s.RenderSecs <= 0 {
		s.RenderSecs = secs
	} else {
		s.RenderSecs = 0.7*s.RenderSecs + 0.3*secs
	}
	return s.save()
}

// RenderAvg é a média de um lance pedido, ou DefaultRender.
func (s *State) RenderAvg() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.RenderSecs <= 0 {
		return DefaultRender
	}
	return time.Duration(s.RenderSecs * float64(time.Second))
}

// Catalog anota que o catálogo da partida já foi para o site.
func (s *State) Catalog(match string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Cataloged == nil {
		s.Cataloged = map[string]time.Time{}
	}
	s.Cataloged[match] = now
	for k, t := range s.Cataloged {
		if now.Sub(t) > 60*24*time.Hour {
			delete(s.Cataloged, k)
		}
	}
	return s.save()
}

func (s *State) HasCatalog(match string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.Cataloged[match]
	return ok
}

// MatchAvg é quanto uma partida leva em média (6 min antes de medir).
func (s *State) MatchAvg() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.AvgSecs <= 0 {
		return 6 * time.Minute
	}
	return time.Duration(s.AvgSecs * float64(time.Second))
}
