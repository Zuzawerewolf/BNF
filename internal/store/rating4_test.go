package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Regra: a conquista do bônus permanente fica no arquivo, sobrevive a reabrir, nunca é trocada
// e um arquivo ilegível não é sobrescrito.
func TestRating4Book(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rating4.json")
	at := time.Date(2026, 10, 10, 1, 57, 3, 0, time.UTC)
	b, err := OpenRating4(path)
	if err != nil {
		t.Fatal(err)
	}
	if added, err := b.Add(map[string]Rating4{"1": {At: at, Value: 4.03, Match: "m1"}}); err != nil || !added {
		t.Fatalf("Add: %v %v", added, err)
	}
	if added, err := b.Add(map[string]Rating4{"1": {At: at.Add(time.Hour), Value: 5}}); err != nil || added {
		t.Errorf("quem já está não é trocado: %v %v", added, err)
	}
	b2, err := OpenRating4(path)
	if err != nil {
		t.Fatal(err)
	}
	got := b2.Snapshot()["1"]
	if !got.At.Equal(at) || got.Value != 4.03 || got.Match != "m1" {
		t.Errorf("reaberto: %+v", got)
	}
	if tmps, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(tmps) > 0 {
		t.Errorf("sobrou temporário no DATA_DIR: %v", tmps)
	}
	// O arquivo some (troca do rsync na réplica): quem já foi lido continua.
	os.Remove(path)
	if _, err := b2.Reload(); err != nil || len(b2.Snapshot()) != 1 {
		t.Errorf("arquivo sumido não apaga a conquista: %v %v", b2.Snapshot(), err)
	}
	if err := os.WriteFile(path, []byte("{quebrado"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b2.Add(map[string]Rating4{"2": {At: at, Value: 4.5}}); err == nil {
		t.Error("arquivo ilegível não pode ser sobrescrito")
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{quebrado" {
		t.Errorf("o arquivo ilegível mudou: %q", raw)
	}
}

// Regra: o arquivo ilegível ganha um .bak por conteúdo, não um a cada publicação.
func TestRating4BackupOncePerContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rating4.json")
	if err := os.WriteFile(path, []byte("{quebrado"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := OpenRating4(path)
	if err == nil {
		t.Fatal("arquivo ilegível devia dar erro")
	}
	for range 5 {
		b.Reload()
		b.Add(map[string]Rating4{"1": {Value: 4}})
	}
	// Outro processo (reinício) não copia de novo o mesmo conteúdo.
	OpenRating4(path)
	baks, _ := filepath.Glob(path + ".bak-*")
	if len(baks) != 1 {
		t.Fatalf("queria 1 .bak, veio %v", baks)
	}
	// Conteúdo novo, ainda ilegível: uma cópia a mais.
	os.WriteFile(path, []byte("[outro"), 0o600)
	time.Sleep(10 * time.Millisecond)
	b.Reload()
	b.Reload()
	if baks, _ = filepath.Glob(path + ".bak-*"); len(baks) != 2 {
		t.Errorf("conteúdo novo ganha um .bak: %v", baks)
	}
}

// Regra: as duas instâncias da troca de versão gravam o mesmo arquivo; nenhuma conquista se perde.
func TestRating4TwoWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rating4.json")
	a, _ := OpenRating4(path)
	b, _ := OpenRating4(path)
	var wg sync.WaitGroup
	for i := range 20 {
		w := a
		if i%2 == 1 {
			w = b
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := w.Add(map[string]Rating4{fmt.Sprint(i): {Value: 4}}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	c, err := OpenRating4(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Snapshot(); len(got) != 20 {
		var ids []string
		for id := range got {
			ids = append(ids, id)
		}
		t.Errorf("queria as 20 conquistas no arquivo, ficaram %d: %s", len(got), strings.Join(ids, ","))
	}
}
