package clipper

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	s1    = "76561198000000001"
	auth  = "ABCD-EFGH2-JKLM"
	code1 = "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2"
	code2 = "CSGO-ABCDE-FGHJK-LMNOP-QRSTU-VWXYZ"
)

func TestCodesSetAdvanceDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demos.json")
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	for _, bad := range []struct {
		steam, auth, known string
		want               error
	}{
		{"123", auth, code1, ErrBadSteam},
		{s1, "ABCD-EFGH-JKLM", code1, ErrBadAuth},
		{s1, auth, "CSGO-00000-fhijk-mnopq-rstuv-wxyz2", ErrBadShare},
	} {
		if err := c.Set(bad.steam, bad.auth, bad.known, 7, now); !errors.Is(err, bad.want) {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	if err := c.Set(s1, "abcd-efgh2-jklm", code1, 7, now); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("permissão %v", st.Mode().Perm())
	}
	// Outra instância lê o mesmo arquivo.
	other, _ := Open(path)
	got, ok := other.Get(s1)
	if !ok || got.Auth != auth || got.Known != code1 || got.By != 7 {
		t.Fatalf("lido: %+v", got)
	}
	if err := other.MarkBroken(s1, "HTTP 403"); err != nil {
		t.Fatal(err)
	}
	if moved, err := c.Advance(s1, "CSGO-ABCDE-FGHJK-LMNOP-QRSTU-VWXY2", code2); err != nil || moved {
		t.Fatalf("avanço a partir de código velho: %v %v", moved, err)
	}
	if moved, err := c.Advance(s1, code1, code2); err != nil || !moved {
		t.Fatalf("avanço: %v %v", moved, err)
	}
	if x, _ := other.Get(s1); x.Known != code2 || x.Broken != "" {
		t.Fatalf("depois do avanço: %+v", x)
	}
	if had, err := c.Delete(s1); err != nil || !had || len(other.List()) != 0 {
		t.Fatalf("delete: %v %v %+v", had, err, other.List())
	}
}

func TestCodesUnreadableIsNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demos.json")
	os.WriteFile(path, []byte("{"), 0o600)
	c, err := Open(path)
	if err == nil {
		t.Fatal("arquivo quebrado tinha que dar erro")
	}
	if err := c.Set(s1, auth, code1, 1, time.Now()); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("gravou por cima: %v", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{" {
		t.Fatal("arquivo mudou")
	}
}
