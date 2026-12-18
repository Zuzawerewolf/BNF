package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/bnfapi"
	"github.com/Zuzawerewolf/BNF/clipper/internal/gc"
	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
	"github.com/Zuzawerewolf/BNF/clipper/internal/steamapi"
)

const (
	lobo  = "76561198000000001"
	gata  = "76561198000000002"
	codeA = "CSGO-aaaaa-aaaaa-aaaaa-aaaaa-aaaaa"
	codeB = "CSGO-bbbbb-bbbbb-bbbbb-bbbbb-bbbbb"
)

type site struct {
	known    string // código cadastrado do Lobo; vazio usa um que nem é código
	requests []bnfapi.Request
	advanced [][3]string
	broken   map[string]string
	uploads  []bnfapi.Meta
	failUp   bool
}

func (s *site) Players(context.Context) (bnfapi.Players, error) {
	known := s.known
	if known == "" {
		known = "CSGO-0"
	}
	return bnfapi.Players{
		Requests: s.requests,
		Players:  []bnfapi.Player{{Steam64: lobo, Name: "Lobo", Auth: "AAAA-AAAAA-AAAA", Known: known}, {Steam64: gata, Name: "Gata", Auth: "BBBB-BBBBB-BBBB", Known: "CSGO-x"}},
		Pack:     []bnfapi.Player{{Steam64: lobo, Name: "Lobo"}, {Steam64: gata, Name: "Gata"}},
	}, nil
}
func (s *site) Advance(_ context.Context, id, from, to string) error {
	s.advanced = append(s.advanced, [3]string{id, from, to})
	return nil
}
func (s *site) Broken(_ context.Context, id, reason string) error {
	if s.broken == nil {
		s.broken = map[string]string{}
	}
	s.broken[id] = reason
	return nil
}
func (s *site) Upload(_ context.Context, m bnfapi.Meta, path string) (string, string, bool, error) {
	if s.failUp {
		return "", "", false, errors.New("site fora")
	}
	if _, err := os.Stat(path); err != nil {
		return "", "", false, err
	}
	s.uploads = append(s.uploads, m)
	return "1", "/clips#" + m.Key, false, nil
}

type steam struct{}

func (steam) Next(_ context.Context, id, auth, known string) (string, error) {
	if id == gata {
		return "", steamapi.ErrAuth
	}
	switch known {
	case "CSGO-0", "CSGO-sssss-sssss-sssss-sssss-sssss":
		return codeA, nil
	case codeA:
		return codeB, nil
	}
	return "", steamapi.ErrNoNew
}

type resolver struct{}

func (resolver) Resolve(_ context.Context, code string) (gc.Result, error) {
	if code == codeB {
		return gc.Result{}, gc.ErrNoDemo
	}
	return gc.Result{URL: "http://replay1.valve.net/730/a.dem.bz2", MatchID: "3001", MatchTime: time.Unix(1734400000, 0)}, nil
}

type fetcher struct{ n int }

func (f *fetcher) Fetch(_ context.Context, link, dst string) error {
	f.n++
	os.MkdirAll(filepath.Dir(dst), 0o755)
	return os.WriteFile(dst, []byte("demo"), 0o644)
}

type studio struct{ loaded, recorded int }

func (s *studio) Load(context.Context, string, string) error { s.loaded++; return nil }
func (s *studio) Record(_ context.Context, _ highlight.Match, mo highlight.Moment, _, out string) error {
	s.recorded++
	return os.WriteFile(out, []byte("mp4"), 0o644)
}

func parse(string, map[string]bool) (highlight.Match, error) {
	var kills []highlight.Kill
	for i := range 4 {
		kills = append(kills, highlight.Kill{Tick: 1000 + i*64, Round: 3, Killer: lobo, Victim: "x", Weapon: "AK-47", Headshot: true})
	}
	return highlight.Match{Map: "de_mirage", TickRate: 64, Names: map[string]string{lobo: "lobo_ingame"},
		Rounds: []highlight.Round{{Num: 3, StartTick: 500, EndTick: 3000, Winner: "T"}}, Kills: kills}, nil
}

func TestRunnerEndToEnd(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenState(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, f, stu := &site{}, &fetcher{}, &studio{}
	r := &Runner{Site: s, Steam: steam{}, GC: resolver{}, Fetch: f, Studio: stu, State: st, Work: dir, Parse: parse}
	ctx := context.Background()

	pack, err := r.Discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Len() != 2 || len(s.advanced) != 2 || s.advanced[1] != [3]string{lobo, codeA, codeB} {
		t.Fatalf("fila %d avanços %v", st.Len(), s.advanced)
	}
	if s.broken[gata] == "" {
		t.Fatal("não avisou o código quebrado da Gata")
	}
	for {
		job, ok := st.Ready(time.Now())
		if !ok {
			break
		}
		r.Process(ctx, job, pack)
	}
	if st.Len() != 0 || len(s.uploads) != 1 || stu.recorded != 1 {
		t.Fatalf("fila %d uploads %v gravados %d", st.Len(), s.uploads, stu.recorded)
	}
	up := s.uploads[0]
	if up.Key != "3001:"+lobo+":r3:1000" || up.Map != "de_mirage" || up.Title == "" || up.PlayedAt.Unix() != 1734400000 {
		t.Fatalf("%+v", up)
	}
	// O único lance é a jogada da partida e o do MVP da matilha, com a linha de números.
	if !slices.Equal(up.Feature, []string{"jogada", "mvp"}) || up.Stats == "" {
		t.Fatalf("destaque: %+v", up)
	}

	// A mesma partida de novo não entra (já feita), mesmo depois de reabrir o estado.
	st2, _ := OpenState(filepath.Join(dir, "state.json"))
	if added, _ := st2.Enqueue(codeA, lobo, time.Now()); added {
		t.Fatal("partida repetida entrou na fila")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "clips", "*.mp4")); len(left) != 0 {
		t.Fatalf("sobrou clipe: %v", left)
	}
}

func TestRunnerRetriesUpload(t *testing.T) {
	dir := t.TempDir()
	st, _ := OpenState(filepath.Join(dir, "state.json"))
	s, stu := &site{failUp: true}, &studio{}
	r := &Runner{Site: s, Steam: steam{}, GC: resolver{}, Fetch: &fetcher{}, Studio: stu, State: st, Work: dir, Parse: parse}
	pack := map[string]string{lobo: "Lobo"}
	st.Enqueue(codeA, lobo, time.Now())
	job, _ := st.Ready(time.Now())
	r.Process(context.Background(), job, pack)
	if st.Len() != 1 || st.Queue[0].Tries != 1 || !st.Queue[0].Next.After(time.Now()) {
		t.Fatalf("%+v", st.Queue)
	}
	// Volta o site: na próxima tentativa grava e manda.
	s.failUp = false
	job.Tries = 1
	r.Process(context.Background(), job, pack)
	if st.Len() != 0 || len(s.uploads) != 1 {
		t.Fatalf("fila %d uploads %d", st.Len(), len(s.uploads))
	}
	// Uma terceira rodada não grava de novo um lance já mandado.
	st.Enqueue("CSGO-outra", lobo, time.Now())
	j, _ := st.Ready(time.Now())
	before := stu.recorded
	r.Process(context.Background(), j, pack)
	if stu.recorded != before {
		t.Fatal("gravou de novo um lance que já estava no site")
	}
}

func TestStateGivesUp(t *testing.T) {
	st, _ := OpenState(filepath.Join(t.TempDir(), "s.json"))
	st.Enqueue("c", lobo, time.Now())
	for i := range 3 {
		gave, _ := st.Fail("c", errors.New("x"), time.Now(), 3)
		if gave != (i == 2) {
			t.Fatalf("tentativa %d: %v", i, gave)
		}
	}
	if st.Len() != 0 {
		t.Fatal("não desistiu")
	}
}

// Demo que não chegou volta para a fila a cada 10 min, sem gastar tentativa, e só desiste
// com 3 h na fila.
func TestStateWaitsForLateDemo(t *testing.T) {
	st, _ := OpenState(filepath.Join(t.TempDir(), "s.json"))
	t0 := time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)
	st.Enqueue("c", lobo, t0)
	st.Enqueue("d", lobo, t0)
	late := fmt.Errorf("%w: não chegou em 10m", gc.ErrNotYet)
	for at := t0.Add(10 * time.Minute); at.Before(t0.Add(3 * time.Hour)); at = at.Add(20 * time.Minute) {
		if gave, _ := st.Wait("c", late, at, 10*time.Minute, 3*time.Hour); gave {
			t.Fatalf("desistiu às %s", at.Sub(t0))
		}
		// Enquanto espera, a outra partida da fila passa na frente.
		if j, ok := st.Ready(at.Add(time.Minute)); !ok || j.Code != "d" {
			t.Fatalf("às %s a fila deu %+v", at.Sub(t0), j)
		}
		if j, ok := st.Ready(at.Add(10 * time.Minute)); !ok || j.Code != "c" {
			t.Fatalf("não voltou em 10 min: %+v", j)
		}
	}
	if gave, _ := st.Wait("c", late, t0.Add(3*time.Hour), 10*time.Minute, 3*time.Hour); !gave {
		t.Fatal("não desistiu com 3 h")
	}
	if st.Len() != 1 {
		t.Fatal("tirou a partida errada")
	}
}

func TestStateUnreadable(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.json")
	os.WriteFile(p, []byte("{quebrado"), 0o600)
	st, err := OpenState(p)
	if err != nil || st.Len() != 0 {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".bak"); err != nil {
		t.Fatal("não guardou o estado ilegível")
	}
}

func TestRunnerWaitsWhileBusy(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenState(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, stu := &site{}, &studio{}
	inUse, released := true, 0
	r := &Runner{Site: s, Steam: steam{}, GC: resolver{}, Fetch: &fetcher{}, Studio: stu, State: st, Work: dir, Parse: parse,
		Busy:    func(context.Context) (bool, string) { return inUse, "Sunshine" },
		Release: func() { released++ }}
	ctx := context.Background()
	pack, err := r.Discover(ctx)
	if err != nil {
		t.Fatal(err)
	}

	r.Drain(ctx, pack)
	if stu.loaded != 0 || st.Len() != 2 || released != 0 {
		t.Fatalf("em uso: abriu %d, fila %d, largou %d", stu.loaded, st.Len(), released)
	}
	for _, j := range st.Queue {
		if j.Tries != 0 {
			t.Fatalf("em uso não devia contar tentativa: %+v", j)
		}
	}

	// Fica em uso entre o começo da partida e o jogo abrir: volta para a fila sem tentativa.
	calls := 0
	r.Busy = func(context.Context) (bool, string) { calls++; return calls > 1, "Sunshine" }
	r.Drain(ctx, pack)
	if stu.loaded != 0 || released != 1 {
		t.Fatalf("no meio: abriu %d, largou %d", stu.loaded, released)
	}
	for _, j := range st.Queue {
		if j.Tries != 0 {
			t.Fatalf("em uso no meio não devia contar tentativa: %+v", j)
		}
	}

	inUse = false
	r.Busy = func(context.Context) (bool, string) { return inUse, "" }
	r.Drain(ctx, pack)
	if st.Len() != 0 || len(s.uploads) != 1 || released != 2 {
		t.Fatalf("livre: fila %d, uploads %d, largou %d", st.Len(), len(s.uploads), released)
	}
}

func TestRunnerGetsDemoDirectly(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenState(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, stu := &site{}, &studio{}
	var got []string
	get := func(_ context.Context, code, dst string) error {
		got = append(got, code)
		return os.WriteFile(dst, []byte("demo"), 0o644)
	}
	// Sem GC nem Fetch: se o runner usar um deles, o teste quebra com nil.
	r := &Runner{Site: s, Steam: steam{}, Get: get, Studio: stu, State: st, Work: dir, Parse: parse}
	ctx := context.Background()
	pack, err := r.Discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for {
		job, ok := st.Ready(time.Now())
		if !ok {
			break
		}
		if err := r.Process(ctx, job, pack); err != nil {
			t.Log(err)
		}
	}
	// Sem o GC não há id da partida: cada código é uma partida (no teste com GC os dois códigos
	// davam o mesmo id e só subia um).
	if len(got) != 2 || len(s.uploads) != 2 {
		t.Fatalf("baixou %v, enviou %d", got, len(s.uploads))
	}
	if k := s.uploads[0].Key; !strings.HasPrefix(k, got[0]+":") && !strings.HasPrefix(k, got[1]+":") {
		t.Fatalf("a chave do lance tinha que usar o código da partida: %s", k)
	}
}

func TestRunnerQueuesSignupAndRequestsAndReports(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenState(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	const signup, old = "CSGO-sssss-sssss-sssss-sssss-sssss", "CSGO-ooooo-ooooo-ooooo-ooooo-ooooo"
	s := &site{known: signup, requests: []bnfapi.Request{{Steam64: gata, Code: old}, {Steam64: "76561198999999999", Code: codeB}}}
	var boards []bnfapi.Status
	var got []string
	get := func(_ context.Context, code, dst string) error {
		got = append(got, code)
		return os.WriteFile(dst, []byte("demo"), 0o644)
	}
	r := &Runner{Site: s, Steam: steam{}, Get: get, Studio: &studio{}, State: st, Work: dir, Parse: parse,
		Report: func(_ context.Context, b bnfapi.Status) error { boards = append(boards, b); return nil }}
	ctx := context.Background()
	pack, err := r.Discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// O pedido da Gata, a partida do cadastro do Lobo e as duas novas dele; o pedido de quem
	// não é da matilha fica de fora.
	var codes []string
	for _, j := range st.Queue {
		codes = append(codes, j.Code)
	}
	if strings.Join(codes, " ") != old+" "+signup+" "+codeA+" "+codeB {
		t.Fatalf("fila: %v", codes)
	}
	r.Drain(ctx, pack)
	if len(got) != 4 || st.Len() != 0 {
		t.Fatalf("baixou %v, sobrou %d", got, st.Len())
	}
	if len(st.History) != 4 || st.History[0].Code != codeB || st.AvgSecs <= 0 && st.History[0].Clips > 0 {
		t.Fatalf("histórico: %+v média %v", st.History, st.AvgSecs)
	}
	// Antes de cada partida o quadro sai com ela gravando e na frente.
	var sawCurrent bool
	for _, b := range boards {
		if b.Current == signup && len(b.Queue) > 0 && b.Queue[0].Code == signup {
			sawCurrent = true
		}
	}
	if !sawCurrent {
		t.Fatalf("quadro sem a partida gravando: %+v", boards)
	}
	// Já feita, não entra de novo.
	if _, err := r.Discover(ctx); err != nil || st.Len() != 0 {
		t.Fatalf("voltou para a fila: %d %v", st.Len(), err)
	}
}
