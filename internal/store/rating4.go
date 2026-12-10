package store

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Rating4 é a conquista que dá o bônus permanente da Nota do Grupo (BNF 1.2): o Leetify Rating
// reconstruído do "Partida a Partida" (stats.fillLeetify) chegou a 4.0 ou mais numa partida.
// Fica gravado porque a série só cobre as partidas do /matches: quando a partida sai da janela,
// o bônus continua.
type Rating4 struct {
	At    time.Time `json:"at"`              // quando terminou a partida em que o rating chegou lá
	Value float64   `json:"value"`           // o rating reconstruído naquela partida
	Match string    `json:"match,omitempty"` // id da partida no Leetify
}

// Rating4Book guarda as conquistas em DATA_DIR/rating4.json, por steam64, fora do cache: o cache
// é apagado por regra do Leetify depois de 8 horas, e o bônus é permanente. Só cresce: quem
// entrou não sai e a primeira conquista não é trocada.
//
// Na troca de versão as duas instâncias gravam o mesmo DATA_DIR, então Add trava rating4.lock
// (flock, como o mix.lock), relê, junta, grava e destrava. Arquivo ilegível nunca é sobrescrito, e
// o conteúdo dele vai uma vez só para um rating4.json.bak-<data> (um por conteúdo, pelo sha256).
// A réplica recebe o arquivo pela cópia do state (deploy/bnf-replica.sh), que pula *.lock e *.tmp.
type Rating4Book struct {
	path string

	mu    sync.Mutex
	m     map[string]Rating4
	mtime time.Time
	bad   bool
	// badSum é o conteúdo ilegível que já tem cópia num .bak.
	badSum [32]byte
}

// OpenRating4 lê o arquivo se existir. Arquivo ilegível devolve erro e uma lista vazia, só de leitura.
func OpenRating4(path string) (*Rating4Book, error) {
	b := &Rating4Book{path: path, m: map[string]Rating4{}}
	_, err := b.Reload()
	return b, err
}

// Reload relê o arquivo se ele mudou desde a última leitura (a líder ou a outra instância pode ter gravado).
func (b *Rating4Book) Reload() (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.loadLocked(false)
}

func (b *Rating4Book) loadLocked(force bool) (bool, error) {
	st, err := os.Stat(b.path)
	if errors.Is(err, os.ErrNotExist) {
		// Sem arquivo não apaga o que já foi lido: a conquista é permanente, e o arquivo some
		// por um instante na troca do rsync da réplica.
		b.bad = false
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !force && !b.bad && st.ModTime().Equal(b.mtime) {
		return false, nil
	}
	raw, err := os.ReadFile(b.path)
	if err == nil {
		m := map[string]Rating4{}
		if err = json.Unmarshal(raw, &m); err == nil {
			changed := false
			for id, r := range m {
				if _, ok := b.m[id]; !ok {
					b.m[id], changed = r, true
				}
			}
			b.mtime, b.bad = st.ModTime(), false
			return changed, nil
		}
		b.backup(raw)
	}
	b.bad = true
	return false, fmt.Errorf("lendo %s: %w", b.path, err)
}

// backup guarda o conteúdo ilegível antes de qualquer coisa mexer no arquivo, uma cópia por
// conteúdo: a publicação relê a cada ciclo e não pode encher o DATA_DIR de cópias iguais.
func (b *Rating4Book) backup(raw []byte) {
	sum := sha256.Sum256(raw)
	if sum == b.badSum {
		return
	}
	baks, _ := filepath.Glob(b.path + ".bak-*")
	for _, f := range baks {
		if old, err := os.ReadFile(f); err == nil && sha256.Sum256(old) == sum {
			b.badSum = sum
			return
		}
	}
	bak := b.path + ".bak-" + time.Now().UTC().Format("20060102T150405.000000000Z")
	if os.WriteFile(bak, raw, 0o600) == nil {
		b.badSum = sum
	}
}

// Snapshot devolve uma cópia: quem recebe pode guardar sem travar nada.
func (b *Rating4Book) Snapshot() map[string]Rating4 {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]Rating4, len(b.m))
	for id, r := range b.m {
		out[id] = r
	}
	return out
}

// Add grava quem ainda não estava no arquivo. Quem já estava fica com a conquista de antes.
// Devolve true se gravou alguém novo.
func (b *Rating4Book) Add(in map[string]Rating4) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	lf, err := os.OpenFile(filepath.Join(filepath.Dir(b.path), "rating4.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false, err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return false, err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	if _, err := b.loadLocked(true); err != nil {
		return false, err
	}
	var added []string
	for id, r := range in {
		if _, ok := b.m[id]; ok || id == "" {
			continue
		}
		b.m[id] = r
		added = append(added, id)
	}
	if len(added) == 0 {
		return false, nil
	}
	if err := b.saveLocked(); err != nil {
		for _, id := range added {
			delete(b.m, id)
		}
		return false, err
	}
	return true, nil
}

// saveLocked grava num temporário só desta escrita, força para o disco e só então troca, para uma
// queda no meio não deixar um JSON pela metade. O nome termina em .tmp, que a cópia da réplica pula.
func (b *Rating4Book) saveLocked() error {
	raw, err := json.MarshalIndent(b.m, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(b.path), filepath.Base(b.path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		f.Close()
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
	if err := os.Rename(tmp, b.path); err != nil {
		return err
	}
	if st, err := os.Stat(b.path); err == nil {
		b.mtime = st.ModTime()
	}
	return nil
}
