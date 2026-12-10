package mix

import (
	"encoding/json"
	"errors"
	"fmt"
	stdmaps "maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"
)

// Store guarda os mixes em DATA_DIR/mix.json.
type Store struct {
	dir  string
	mu   sync.Mutex
	list []Mix
	seen os.FileInfo
}

// Open abre (ou cria) o armazenamento em dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reload(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) path() string { return filepath.Join(s.dir, "mix.json") }

// reload relê o arquivo se ele mudou. Precisa de s.mu travado.
func (s *Store) reload() error {
	st, err := os.Stat(s.path())
	if errors.Is(err, os.ErrNotExist) {
		s.list, s.seen = nil, nil
		return nil
	}
	if err != nil {
		return err
	}
	if s.seen != nil && os.SameFile(s.seen, st) && st.ModTime().Equal(s.seen.ModTime()) && st.Size() == s.seen.Size() {
		return nil
	}
	raw, err := os.ReadFile(s.path())
	if err != nil {
		return err
	}
	var list []Mix
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &list); err != nil {
			return fmt.Errorf("mix.json ilegível: %w", err)
		}
	}
	s.list, s.seen = list, st
	return nil
}

// List devolve os mixes, do mais novo para o mais velho.
func (s *Store) List() []Mix {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reload()
	out := slices.Clone(s.list)
	slices.SortStableFunc(out, func(a, b Mix) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

// Get acha um mix pelo id.
func (s *Store) Get(id string) (Mix, bool) {
	for _, m := range s.List() {
		if m.ID == id {
			return m, true
		}
	}
	return Mix{}, false
}

// Active é o mix que ainda vale no chat, o mais novo.
func (s *Store) Active(chat int64, now time.Time) (Mix, bool) {
	for _, m := range s.List() {
		if m.Chat == chat && m.Active(now) {
			return m, true
		}
	}
	return Mix{}, false
}

// ForClip é o mix em que a pessoa jogou há pouco, para um clipe dela entrar nele.
func (s *Store) ForClip(tg int64, now time.Time) (Mix, bool) {
	for _, m := range s.List() {
		if (m.State == StateClosed || m.State == StateDone) && m.Has(tg) && !m.ClosedAt.IsZero() && now.Sub(m.ClosedAt) < ClipWindow {
			return m, true
		}
	}
	return Mix{}, false
}

// Add guarda um mix novo.
func (s *Store) Add(m Mix) error {
	return s.modify(func(list []Mix) ([]Mix, error) {
		list = append(list, m)
		if len(list) > MaxKept {
			slices.SortStableFunc(list, func(a, b Mix) int { return a.CreatedAt.Compare(b.CreatedAt) })
			list = list[len(list)-MaxKept:]
		}
		return list, nil
	})
}

// Update aplica fn no mix id e grava. Se fn falhar, nada muda.
func (s *Store) Update(id string, fn func(m *Mix) error) (Mix, error) {
	var out Mix
	err := s.modify(func(list []Mix) ([]Mix, error) {
		i := slices.IndexFunc(list, func(m Mix) bool { return m.ID == id })
		if i < 0 {
			return nil, ErrNotFound
		}
		m := list[i].clone()
		if err := fn(&m); err != nil {
			return nil, err
		}
		list[i], out = m, m
		return list, nil
	})
	return out, err
}

// errSame avisa a modify que fn não mudou nada e o arquivo fica como está.
var errSame = errors.New("nada mudou")

// Expiring são os lobbies que já passaram da data (Mix.Expired), do que venceu
// primeiro para o último. Só lê: quem tira do arquivo é Drop.
func (s *Store) Expiring(now time.Time) []Mix {
	var out []Mix
	for _, m := range s.List() {
		if m.Expired(now) {
			out = append(out, m)
		}
	}
	slices.SortStableFunc(out, func(a, b Mix) int { return a.ExpiresAt().Compare(b.ExpiresAt()) })
	return out
}

// Drop tira do arquivo os mixes de ids que continuam vencidos e devolve os que saíram.
// A conferência é feita com o arquivo travado, para não apagar um mix que outro processo
// acabou de anotar ou reabrir. Sem nada para tirar, não grava.
func (s *Store) Drop(now time.Time, ids []string) ([]Mix, error) {
	var gone []Mix
	err := s.modify(func(list []Mix) ([]Mix, error) {
		gone = nil
		keep := list[:0]
		for _, m := range list {
			if slices.Contains(ids, m.ID) && m.Expired(now) {
				gone = append(gone, m)
				continue
			}
			keep = append(keep, m)
		}
		if len(gone) == 0 {
			return nil, errSame
		}
		return keep, nil
	})
	if errors.Is(err, errSame) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return gone, nil
}

// modify trava o arquivo, relê, aplica fn e grava.
func (s *Store) modify(fn func(list []Mix) ([]Mix, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	lf, err := os.OpenFile(filepath.Join(s.dir, "mix.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	s.seen = nil
	if err := s.reload(); err != nil {
		return err
	}
	list, err := fn(slices.Clone(s.list))
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		return err
	}
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path()); err != nil {
		return err
	}
	s.list = list
	if st, err := os.Stat(s.path()); err == nil {
		s.seen = st
	}
	return nil
}

// clone copia tudo o que fn pode mexer, para um erro no meio não sujar a lista em memória.
func (m Mix) clone() Mix {
	m.Players = slices.Clone(m.Players)
	m.Bench = slices.Clone(m.Bench)
	m.Games = slices.Clone(m.Games)
	m.Teams = slices.Clone(m.Teams)
	for i := range m.Teams {
		m.Teams[i].Players = slices.Clone(m.Teams[i].Players)
	}
	m.Votes = stdmaps.Clone(m.Votes)
	m.MVPVotes = stdmaps.Clone(m.MVPVotes)
	if m.Draft != nil {
		d := *m.Draft
		d.Pool = slices.Clone(d.Pool)
		m.Draft = &d
	}
	if m.Veto != nil {
		v := *m.Veto
		v.Pool = slices.Clone(v.Pool)
		v.Bans = slices.Clone(v.Bans)
		m.Veto = &v
	}
	return m
}
