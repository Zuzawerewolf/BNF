package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sync"
	"time"
)

// ErrMarksUnreadable é devolvido ao gravar quando cheaters.json existe e não dá para ler.
// Gravar por cima apagaria as marcas que ainda estão no arquivo, então a escrita é recusada.
var ErrMarksUnreadable = errors.New("cheaters.json ilegível: conserte ou apague o arquivo (a cópia ficou em cheaters.json.bak)")

// Mark é a marca "essa partida tinha cheater". A partida marcada sai da conta de todo mundo
// que jogou nela, e a Nota do Grupo é recalculada sem ela.
// Com Cleared, é o contrário: alguém da matilha conferiu uma partida que a detecção automática
// tirou da conta e disse que não tinha cheater. Ela volta para a conta e a detecção não a tira mais.
type Mark struct {
	By      string    `json:"by"` // nome do amigo que marcou (só para exibir)
	At      time.Time `json:"at"`
	Cleared bool      `json:"cleared,omitempty"`
}

// MatchIDPattern é o formato aceito para o id de partida vindo de fora (link do site, callback da bot).
// Cabe no start do Telegram (64 caracteres) junto do prefixo.
var MatchIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{4,56}$`)

// Marks guarda as marcas em DATA_DIR/cheaters.json, fora do cache: o cache é apagado
// por regra do Leetify depois de 8 horas, e a marca é decisão nossa.
// Duas instâncias podem dividir o arquivo durante a troca de versão, então Set e Unset
// relêem o arquivo antes de alterar, e nunca gravam por cima de um arquivo ilegível.
type Marks struct {
	path string

	mu    sync.Mutex
	m     map[string]Mark
	mtime time.Time
	bad   bool // o arquivo existe e não foi lido; a escrita fica bloqueada
}

// OpenMarks lê o arquivo se existir. Arquivo ilegível devolve erro e uma lista vazia, só de leitura.
func OpenMarks(path string) (*Marks, error) {
	k := &Marks{path: path, m: map[string]Mark{}}
	_, err := k.Reload()
	return k, err
}

// Reload relê o arquivo se ele mudou desde a última leitura (a outra instância pode ter gravado).
func (k *Marks) Reload() (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.loadLocked(false)
}

func (k *Marks) loadLocked(force bool) (bool, error) {
	st, err := os.Stat(k.path)
	if errors.Is(err, os.ErrNotExist) {
		changed := len(k.m) > 0
		k.m, k.mtime, k.bad = map[string]Mark{}, time.Time{}, false
		return changed, nil
	}
	if err != nil {
		return false, err
	}
	if !force && !k.bad && st.ModTime().Equal(k.mtime) {
		return false, nil
	}
	raw, err := os.ReadFile(k.path)
	if err == nil {
		m := map[string]Mark{}
		if err = json.Unmarshal(raw, &m); err == nil {
			if m == nil { // o arquivo continha "null"
				m = map[string]Mark{}
			}
			changed := len(m) != len(k.m)
			for id, mk := range m {
				if old, ok := k.m[id]; !ok || old.By != mk.By || !old.At.Equal(mk.At) || old.Cleared != mk.Cleared {
					changed = true
				}
			}
			k.m, k.mtime, k.bad = m, st.ModTime(), false
			return changed, nil
		}
		// Guarda o que estava lá antes de qualquer coisa mexer no arquivo.
		_ = os.WriteFile(k.path+".bak", raw, 0o600)
	}
	k.bad = true
	return false, fmt.Errorf("lendo %s: %w", k.path, err)
}

// Snapshot devolve uma cópia: quem recebe pode guardar sem travar nada.
func (k *Marks) Snapshot() map[string]Mark {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make(map[string]Mark, len(k.m))
	for id, m := range k.m {
		out[id] = m
	}
	return out
}

// Has diz se a partida está marcada como "tinha cheater". Liberação (Cleared) não conta.
func (k *Marks) Has(id string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	mk, ok := k.m[id]
	return ok && !mk.Cleared
}

// Set marca a partida. Devolve false, sem erro, se ela já estava marcada.
// Uma liberação anterior (Cleared) é trocada pela marca.
func (k *Marks) Set(id, by string, now time.Time) (bool, error) {
	return k.put(id, Mark{By: by, At: now.UTC()})
}

// Clear libera a partida que a detecção automática tirou da conta. Também troca uma marca
// manual: a partida volta inteira para a conta. Devolve false, sem erro, se já estava liberada.
func (k *Marks) Clear(id, by string, now time.Time) (bool, error) {
	return k.put(id, Mark{By: by, At: now.UTC(), Cleared: true})
}

func (k *Marks) put(id string, mk Mark) (bool, error) {
	if !MatchIDPattern.MatchString(id) {
		return false, errors.New("id de partida inválido")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := k.loadLocked(true); err != nil {
		return false, ErrMarksUnreadable
	}
	prev, had := k.m[id]
	if had && prev.Cleared == mk.Cleared {
		return false, nil
	}
	k.m[id] = mk
	if err := k.saveLocked(); err != nil {
		if had {
			k.m[id] = prev
		} else {
			delete(k.m, id)
		}
		return false, err
	}
	return true, nil
}

// Unset tira a marca. Devolve false, sem erro, se não estava marcada.
func (k *Marks) Unset(id string) (bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := k.loadLocked(true); err != nil {
		return false, ErrMarksUnreadable
	}
	prev, ok := k.m[id]
	if !ok {
		return false, nil
	}
	delete(k.m, id)
	if err := k.saveLocked(); err != nil {
		k.m[id] = prev
		return false, err
	}
	return true, nil
}

// saveLocked grava num arquivo temporário, força para o disco e só então troca, para uma queda
// no meio não deixar um JSON pela metade no lugar do arquivo bom.
func (k *Marks) saveLocked() error {
	raw, err := json.Marshal(k.m)
	if err != nil {
		return err
	}
	tmp := k.path + ".tmp"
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
	if err := os.Rename(tmp, k.path); err != nil {
		return err
	}
	if st, err := os.Stat(k.path); err == nil {
		k.mtime = st.ModTime()
	}
	return nil
}
