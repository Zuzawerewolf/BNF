package views

import (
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
