package suggest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClean(t *testing.T) {
	if _, err := Clean("   "); err != ErrEmpty {
		t.Fatalf("vazia: %v", err)
	}
	if _, err := Clean("<b></b>"); err != ErrEmpty {
		t.Fatalf("só tag: %v", err)
	}
	got, err := Clean("  <script>alert(1)</script>um rank de clutch  ")
	if err != nil || strings.Contains(got, "<") || !strings.Contains(got, "um rank de clutch") {
		t.Fatalf("html: %q %v", got, err)
	}
	if _, err := Clean(strings.Repeat("a", MaxRunes+1)); err != ErrBig {
		t.Fatalf("grande: %v", err)
	}
	if got, err := Clean(strings.Repeat("á", MaxRunes)); err != nil || len([]rune(got)) != MaxRunes {
		t.Fatalf("no limite: %v %d", err, len([]rune(got)))
	}
}

func TestBoxAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sugestoes.jsonl")
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Add("um mapa novo", time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "um mapa novo") || !strings.Contains(string(raw), "2026-12-07T15:00:00Z") {
		t.Fatalf("arquivo: %s", raw)
	}
}
