// Package views conta quantas vezes cada clip foi tocado no site.
//
// A contagem fica na memória e vai para DATA_DIR/views.json a cada Flush. Na
// troca de versão as duas instâncias podem contar ao mesmo tempo, então o Flush
// trava o arquivo, relê e soma só o que esta instância contou desde o último.
package views

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const (
	// Repeat é quanto tempo o mesmo endereço demora para contar de novo no mesmo clip.
	Repeat = 6 * time.Hour
	// maxSeen limita a memória de quem já viu, para ninguém encher com pedidos falsos.
	maxSeen = 50000
)

type Store struct {
	dir     string
	mu      sync.Mutex
	base    map[string]int // o que estava no arquivo na última leitura
	pending map[string]int // o que esta instância contou e ainda não gravou
	seen    map[string]time.Time
	// readOnly é a réplica: só lê o views.json que a líder grava (e a cópia traz), não conta
	// nem grava, e não cria o lock (a pasta é montada só para leitura).
	readOnly bool
}

func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, base: map[string]int{}, pending: map[string]int{}, seen: map[string]time.Time{}}
	if err := s.Flush(); err != nil {
		return nil, err
	}
	return s, nil
}

// OpenReadOnly abre as contagens só para mostrar, como na réplica. Flush relê o arquivo.
func OpenReadOnly(dir string) (*Store, error) {
	s := &Store{dir: dir, base: map[string]int{}, pending: map[string]int{}, seen: map[string]time.Time{}, readOnly: true}
	if err := s.Flush(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) path() string { return filepath.Join(s.dir, "views.json") }

// Hit conta uma view de who (o endereço de quem tocou) no clip id.
// Devolve false quando a mesma pessoa já contou há pouco.
func (s *Store) Hit(id, who string, now time.Time) bool {
	if id == "" || s.readOnly {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := who + "|" + id
	if at, ok := s.seen[key]; ok && now.Sub(at) < Repeat {
		return false
	}
	if len(s.seen) >= maxSeen {
		for k, at := range s.seen {
			if now.Sub(at) >= Repeat {
				delete(s.seen, k)
			}
		}
		if len(s.seen) >= maxSeen {
			return false
		}
	}
	s.seen[key] = now
	s.pending[id]++
	return true
}

// Count é o total de views do clip: o gravado mais o que ainda não foi.
func (s *Store) Count(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.base[id] + s.pending[id]
}

// Snapshot copia todas as contagens.
func (s *Store) Snapshot() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]int, len(s.base)+len(s.pending))
	for k, v := range s.base {
		out[k] = v
	}
	for k, v := range s.pending {
		out[k] += v
	}
	return out
}

// Flush grava o que foi contado e lê o que a outra instância contou.
func (s *Store) Flush() error {
	if s.readOnly {
		disk, err := s.read()
		if err != nil {
			return err
		}
		s.mu.Lock()
		s.base = disk
		s.mu.Unlock()
		return nil
	}
	lf, err := os.OpenFile(filepath.Join(s.dir, "views.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)

	disk, err := s.read()
	if errors.Is(err, errCorrupt) {
		// Arquivo estragado não pode zerar o contador de ninguém: guarda à parte e segue.
		os.Rename(s.path(), s.path()+".bad")
		disk, err = map[string]int{}, nil
	}
	if err != nil {
		return err
	}

	s.mu.Lock()
	pending := s.pending
	s.pending = map[string]int{}
	s.mu.Unlock()

	for k, v := range pending {
		disk[k] += v
	}
	if len(pending) > 0 {
		out, err := json.Marshal(disk)
		if err == nil {
			tmp := s.path() + ".tmp"
			if err = os.WriteFile(tmp, out, 0o600); err == nil {
				err = os.Rename(tmp, s.path())
			}
		}
		if err != nil {
			// Devolve o que não gravou para tentar de novo no próximo.
			s.mu.Lock()
			for k, v := range pending {
				s.pending[k] += v
			}
			s.mu.Unlock()
			return err
		}
	}
	s.mu.Lock()
	s.base = disk
	s.mu.Unlock()
	return nil
}

var errCorrupt = errors.New("views.json estragado")

// read lê o views.json; sem arquivo, é tudo zero.
func (s *Store) read() (map[string]int, error) {
	disk := map[string]int{}
	raw, err := os.ReadFile(s.path())
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	case len(raw) > 0:
		if err := json.Unmarshal(raw, &disk); err != nil {
			return nil, errCorrupt
		}
	}
	return disk, nil
}
