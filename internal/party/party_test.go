package party

import (
	"path/filepath"
	"testing"
)

func TestPadraoETresComDestaque(t *testing.T) {
	c := Load("")
	if c.AutoMin() != 3 || !c.Destaques {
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
	if Load(filepath.Join(dir, "nao-existe.json")).AutoMin() != 3 {
		t.Fatal("sem arquivo volta para 3")
	}
}
