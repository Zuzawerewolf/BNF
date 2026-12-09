package party

import (
	"path/filepath"
	"testing"
)

func TestPadraoDoisComDestaque(t *testing.T) {
	c := Load("")
	if c.AutoMin() != 2 || !c.Destaques {
		t.Fatalf("fábrica: %+v", c)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "aviso.json")
	if err := Save(path, Config{Min: 4, Destaques: false}); err != nil {
		t.Fatal(err)
	}
	got := Load(path)
	if got.AutoMin() != 4 || got.Destaques {
		t.Fatalf("gravado: %+v", got)
	}
	if err := Save(path, Config{Min: 1, Destaques: true}); err == nil {
		t.Fatal("mínimo 1 não pode gravar")
	}
	if Load(filepath.Join(dir, "nao-existe.json")).AutoMin() != 2 {
		t.Fatal("sem arquivo volta para 2")
	}
}
