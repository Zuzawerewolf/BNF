package views

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHitDedupAndTwoInstances(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	a, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Open(dir)
	if !a.Hit("c-1", "ip1", now) || a.Hit("c-1", "ip1", now.Add(time.Hour)) {
		t.Fatal("o mesmo endereço contou duas vezes em uma hora")
	}
	if !a.Hit("c-1", "ip1", now.Add(Repeat)) {
		t.Fatal("depois do intervalo tinha que contar de novo")
	}
	b.Hit("c-1", "ip2", now)
	b.Hit("m-x", "ip2", now)
	if a.Count("c-1") != 2 {
		t.Fatalf("antes de gravar: %d", a.Count("c-1"))
	}
	if err := a.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	a.Flush()
	if a.Count("c-1") != 3 || a.Count("m-x") != 1 || b.Count("c-1") != 3 {
		t.Fatalf("somando as duas instâncias: a=%v b=%v", a.Snapshot(), b.Snapshot())
	}
	c, _ := Open(dir)
	if c.Count("c-1") != 3 {
		t.Fatal("reiniciar perdeu as views")
	}
}

// A réplica lê o que a líder gravou, acompanha as mudanças e nunca conta nem grava nada.
func TestReadOnlyReplica(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	lead, _ := Open(dir)
	lead.Hit("c-1", "ip1", now)
	lead.Flush()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	ro, err := OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ro.Count("c-1") != 1 {
		t.Fatalf("réplica leu %d", ro.Count("c-1"))
	}
	if ro.Hit("c-1", "ip9", now) || ro.Count("c-1") != 1 {
		t.Fatal("a réplica não conta")
	}
	if err := ro.Flush(); err != nil {
		t.Fatalf("flush da réplica numa pasta só de leitura: %v", err)
	}
	os.Chmod(dir, 0o700)
	lead.Hit("c-1", "ip2", now)
	lead.Flush()
	ro.Flush()
	if ro.Count("c-1") != 2 {
		t.Fatalf("a réplica não acompanhou a líder: %d", ro.Count("c-1"))
	}
	if _, err := os.Stat(filepath.Join(dir, "views.json.bad")); err == nil {
		t.Fatal("nada devia ter ido para .bad")
	}
	os.WriteFile(filepath.Join(dir, "views.json"), []byte("{quebrado"), 0o600)
	if err := ro.Flush(); err == nil || ro.Count("c-1") != 2 {
		t.Fatal("arquivo estragado: a réplica mantém o que tinha e não mexe no arquivo")
	}
	if _, err := os.Stat(filepath.Join(dir, "views.json")); err != nil {
		t.Fatal("a réplica não pode mover o arquivo da líder")
	}
}
