package overwatch

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 22, 0, 0, 0, time.UTC)

func demo() *bytes.Reader {
	return bytes.NewReader(append([]byte("PBDEMS2\x00"), bytes.Repeat([]byte{1}, 500)...))
}

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func add(t *testing.T, s *Store, by int64) Case {
	t.Helper()
	c, err := s.Add(Case{By: by, ByName: "@zuza", Suspect: "  fulano   do  time  B "}, demo(), t0)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOneVotePerPersonAndChange(t *testing.T) {
	s := open(t, t.TempDir())
	c := add(t, s, 1)
	if c.Suspect != "fulano do time B" || !c.Deadline.Equal(t0.Add(Window)) {
		t.Fatalf("caso salvo errado: %+v", c)
	}
	if _, changed, err := s.Vote(c.ID, 2, Cheater, t0); err != nil || !changed {
		t.Fatalf("primeiro voto: %v %v", changed, err)
	}
	before, _ := os.Stat(filepath.Join(s.dir, "overwatch.json"))
	if _, changed, err := s.Vote(c.ID, 2, Cheater, t0); err != nil || changed {
		t.Fatalf("clique duplicado não pode mudar nada: %v %v", changed, err)
	}
	if after, _ := os.Stat(filepath.Join(s.dir, "overwatch.json")); !os.SameFile(before, after) {
		t.Fatal("clique duplicado não regrava o arquivo")
	}
	got, changed, err := s.Vote(c.ID, 2, Clean, t0)
	if err != nil || !changed || got.Tally() != (Tally{Clean: 1}) {
		t.Fatalf("trocar o voto: %v %v %+v", changed, err, got.Tally())
	}
	if _, _, err := s.Vote(c.ID, 1, Cheater, t0); !errors.Is(err, ErrOwnCase) {
		t.Fatalf("quem abriu não vota: %v", err)
	}
	if _, _, err := s.Vote(c.ID, 3, "talvez", t0); !errors.Is(err, ErrBadVote) {
		t.Fatalf("voto inválido: %v", err)
	}
}

func TestVerdictIsSimpleMajority(t *testing.T) {
	for _, tc := range []struct {
		t    Tally
		want string
	}{
		{Tally{Cheater: 2, Doubt: 1}, Cheater},
		{Tally{Clean: 3, Cheater: 1, Doubt: 1}, Clean},
		{Tally{Doubt: 1}, Doubt},
		{Tally{Cheater: 2, Clean: 2, Doubt: 1}, ""},
		{Tally{}, ""},
	} {
		if got := tc.t.Verdict(); got != tc.want {
			t.Errorf("%+v = %q, quero %q", tc.t, got, tc.want)
		}
	}
}

func TestSweepClosesAfterSevenDaysAndDeletesDemo(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	c := add(t, s, 1)
	s.Vote(c.ID, 2, Cheater, t0)
	s.Vote(c.ID, 3, Cheater, t0)
	s.Vote(c.ID, 4, Doubt, t0)
	path := filepath.Join(dir, "overwatch", c.File)
	if n, err := s.Sweep(t0.Add(Window - time.Minute)); n != 0 || err != nil {
		t.Fatalf("antes do prazo nada fecha: %d %v", n, err)
	}
	if f, _, err := s.OpenDemo(c.ID, t0.Add(time.Hour)); err != nil {
		t.Fatal("aberto, a demo baixa")
	} else {
		f.Close()
	}

	// Um reinício no meio não perde nada: outra loja no mesmo diretório fecha o que venceu.
	s = open(t, dir)
	if n, err := s.Sweep(t0.Add(Window)); n != 1 || err != nil {
		t.Fatalf("no prazo fecha: %d %v", n, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a demo tinha que ser apagada")
	}
	got, _ := s.Get(c.ID)
	if got.Open() || got.Result != Cheater || got.File != "" || got.Tally().Total() != 3 {
		t.Fatalf("fica só o resultado: %+v", got)
	}
	if _, _, err := s.OpenDemo(c.ID, t0); err == nil {
		t.Fatal("caso fechado não baixa demo")
	}
	if _, _, err := s.Vote(c.ID, 5, Clean, t0); !errors.Is(err, ErrClosed) {
		t.Fatalf("voto depois de fechar: %v", err)
	}
	if n, _ := s.Sweep(t0.Add(2 * Window)); n != 0 {
		t.Fatal("caso fechado não fecha de novo")
	}
}

func TestOrphanDemosAreRemoved(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	c := add(t, s, 1)
	old := filepath.Join(dir, "overwatch", "abcdef0123.dem.tmp")
	fresh := filepath.Join(dir, "overwatch", "0123456789.dem.tmp")
	os.WriteFile(old, []byte("x"), 0o600)
	os.WriteFile(fresh, []byte("x"), 0o600)
	os.Chtimes(old, t0.Add(-3*time.Hour), t0.Add(-3*time.Hour))
	os.Chtimes(fresh, t0, t0)
	s.Sweep(t0)
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("envio interrompido antigo tinha que sair")
	}
	for _, p := range []string{fresh, filepath.Join(dir, "overwatch", c.File)} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s não podia sair: %v", p, err)
		}
	}
}

func TestDefaultLimitFitsCloudflare(t *testing.T) {
	s, err := Open(t.TempDir(), 0)
	if err != nil || s.Max != 95<<20 {
		t.Fatalf("limite padrão = %d, %v", s.Max, err)
	}
}

func TestAddRefusesWhatIsNotAllowed(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Max = 256
	if _, err := s.Add(Case{By: 1, Suspect: "x"}, bytes.NewReader([]byte("<html>oi</html>")), t0); !errors.Is(err, ErrNotDemo) {
		t.Fatalf("arquivo que não é demo: %v", err)
	}
	if _, err := s.Add(Case{By: 1, Suspect: "x"}, demo(), t0); !errors.Is(err, ErrTooBig) {
		t.Fatalf("demo grande demais: %v", err)
	}
	if _, err := s.Add(Case{By: 1}, demo(), t0); !errors.Is(err, ErrNoSuspect) {
		t.Fatalf("sem suspeito: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "overwatch")); len(left) != 0 {
		t.Fatalf("envio recusado não pode deixar arquivo: %v", left)
	}
	s.Max = 1 << 20
	for range PerUser {
		add(t, s, 1)
	}
	if _, err := s.Add(Case{By: 1, Suspect: "x"}, demo(), t0); !errors.Is(err, ErrTooMany) {
		t.Fatalf("limite por pessoa: %v", err)
	}
	for i := range MaxOpen - PerUser {
		add(t, s, int64(10+i))
	}
	if _, err := s.Add(Case{By: 99, Suspect: "x"}, demo(), t0); !errors.Is(err, ErrFull) {
		t.Fatalf("limite total: %v", err)
	}
	if ext, ok := Sniff([]byte{0x28, 0xB5, 0x2F, 0xFD, 0}); !ok || ext != ".dem.zst" {
		t.Fatalf("zstd: %q %v", ext, ok)
	}
}

func TestZipIsNotADemo(t *testing.T) {
	if _, ok := Sniff([]byte("PK\x03\x04qualquer")); ok {
		t.Fatal("zip não entra: não dá para saber se dentro tem uma demo")
	}
}

// slowDemo é uma demo que só termina de chegar quando done fecha.
type slowDemo struct {
	head []byte
	done chan struct{}
}

func (d *slowDemo) Read(p []byte) (int, error) {
	if len(d.head) > 0 {
		n := copy(p, d.head)
		d.head = d.head[n:]
		return n, nil
	}
	<-d.done
	return 0, io.EOF
}

func TestParallelUploadsReserveBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	done := make(chan struct{})
	errs := make(chan error, PerUser+2)
	for range PerUser + 2 {
		go func() {
			_, err := s.Add(Case{By: 1, Suspect: "x"}, &slowDemo{head: []byte("PBDEMS2\x00abc"), done: done}, t0)
			errs <- err
		}()
	}
	// Enquanto as primeiras ainda sobem, as que passam do limite já voltaram sem gravar nada.
	for range 2 {
		select {
		case err := <-errs:
			if !errors.Is(err, ErrTooMany) {
				t.Fatalf("envio além do limite: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("o envio além do limite tinha que voltar antes de gravar")
		}
	}
	// A vaga é reservada antes de o arquivo ser criado: as recusadas podem voltar antes de as
	// reservadas abrirem o arquivo. Espera as reservadas chegarem lá; nunca podem passar disso.
	var files []os.DirEntry
	for wait := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		files, _ = os.ReadDir(filepath.Join(dir, "overwatch"))
		if len(files) >= PerUser || time.Now().After(wait) {
			break
		}
	}
	if len(files) != PerUser {
		t.Fatalf("só as vagas reservadas gravam: %d arquivos", len(files))
	}
	close(done)
	for range PerUser {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if len(s.List()) != PerUser || s.pendingAll != 0 || len(s.pending) != 0 {
		t.Fatalf("%d casos, reservas %d %v", len(s.List()), s.pendingAll, s.pending)
	}
}

func TestUnreadableFileIsNeverOverwritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "overwatch.json")
	os.WriteFile(path, []byte("{quebrado"), 0o600)
	if _, err := Open(dir, 0); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("Open de arquivo ilegível: %v", err)
	}
	baks := func() []string { m, _ := filepath.Glob(path + ".bak-*"); return m }
	if b := baks(); len(b) != 1 {
		t.Fatalf("a cópia do arquivo ilegível tinha que ficar num .bak: %v", b)
	} else if raw, _ := os.ReadFile(b[0]); string(raw) != "{quebrado" {
		t.Fatalf(".bak = %q", raw)
	}
	s := &Store{dir: dir, Max: 1 << 20}
	s.List()
	if len(baks()) != 1 {
		t.Fatal("o mesmo estrago lido de novo não gera outra cópia")
	}
	// Um estrago diferente ganha a sua própria cópia, sem apagar a primeira.
	os.WriteFile(path, []byte("[{outro"), 0o600)
	s.List()
	if len(baks()) != 2 {
		t.Fatalf("cada estrago fica guardado: %v", baks())
	}
	if _, err := s.Add(Case{By: 1, Suspect: "x"}, demo(), t0); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("gravar por cima: %v", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "[{outro" {
		t.Fatal("o arquivo ilegível não pode ser sobrescrito")
	}
}
