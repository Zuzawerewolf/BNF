package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMarksPersistAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cheaters.json")
	a, err := OpenMarks(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	if ok, err := a.Set("abc-123", "Alfa", now); !ok || err != nil {
		t.Fatalf("set: %v %v", ok, err)
	}
	if ok, _ := a.Set("abc-123", "Bravo", now); ok {
		t.Fatal("marcar de novo não muda nada")
	}
	if _, err := a.Set("../x", "Alfa", now); err == nil {
		t.Fatal("id inválido tem que falhar")
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("arquivo: %v %v", st, err)
	}
	b, err := OpenMarks(path)
	if err != nil || !b.Has("abc-123") || b.Snapshot()["abc-123"].By != "Alfa" {
		t.Fatalf("a marca não sobreviveu ao reinício: %v %v", b.Snapshot(), err)
	}
	if ok, _ := a.Unset("abc-123"); !ok {
		t.Fatal("unset")
	}
	// A outra instância enxerga a remoção quando o arquivo muda.
	time.Sleep(10 * time.Millisecond)
	os.Chtimes(path, time.Now().Add(time.Second), time.Now().Add(time.Second))
	if changed, _ := b.Reload(); !changed || b.Has("abc-123") {
		t.Fatal("reload não pegou a remoção")
	}
}

func TestMarksNeverOverwriteUnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cheaters.json")
	os.WriteFile(path, []byte(`{"abc-123": {"by":"Alfa"`), 0o600) // JSON cortado no meio
	k, err := OpenMarks(path)
	if err == nil {
		t.Fatal("arquivo ilegível tinha que devolver erro")
	}
	if _, err := k.Set("def-456", "Alfa", time.Now()); err != ErrMarksUnreadable {
		t.Fatalf("não pode gravar por cima: %v", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != `{"abc-123": {"by":"Alfa"` {
		t.Fatalf("o arquivo foi alterado: %q", raw)
	}
	if raw, err := os.ReadFile(path + ".bak"); err != nil || len(raw) == 0 {
		t.Fatalf("faltou a cópia .bak: %v", err)
	}
	// Consertado o arquivo, volta a gravar.
	os.WriteFile(path, []byte(`{}`), 0o600)
	if ok, err := k.Set("def-456", "Alfa", time.Now()); !ok || err != nil {
		t.Fatalf("depois de consertar: %v %v", ok, err)
	}
}

func TestMarksNullFileAndStaleWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cheaters.json")
	os.WriteFile(path, []byte(`null`), 0o600)
	a, err := OpenMarks(path)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := a.Set("abc-123", "Alfa", time.Now()); !ok || err != nil {
		t.Fatalf("arquivo null não pode derrubar o Set: %v %v", ok, err)
	}
	// Duas instâncias: a segunda abriu antes da marca da primeira e marca outra partida.
	b, _ := OpenMarks(path)
	a.Set("ccc-333", "Alfa", time.Now())
	if ok, err := b.Set("ddd-444", "Bravo", time.Now()); !ok || err != nil {
		t.Fatal(err)
	}
	c, _ := OpenMarks(path)
	if n := len(c.Snapshot()); n != 3 {
		t.Fatalf("nenhuma marca pode se perder na troca de líder: %v", c.Snapshot())
	}
}
