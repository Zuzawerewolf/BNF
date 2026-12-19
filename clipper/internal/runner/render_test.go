package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Zuzawerewolf/BNF/clipper/internal/bnfapi"
	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
)

// catSite é o site de teste com a parte dos lances pedidos.
type catSite struct {
	site
	renders  []bnfapi.Render
	catalogs []bnfapi.Catalog
	failed   map[string]string
}

func (s *catSite) Players(ctx context.Context) (bnfapi.Players, error) {
	p, err := s.site.Players(ctx)
	p.Renders = s.renders
	return p, err
}
func (s *catSite) SendCatalog(_ context.Context, c bnfapi.Catalog) error {
	s.catalogs = append(s.catalogs, c)
	return nil
}
func (s *catSite) RenderFailed(_ context.Context, key, reason string) error {
	if s.failed == nil {
		s.failed = map[string]string{}
	}
	s.failed[key] = reason
	return nil
}

// parseFlash é a partida de teste com um 2K seco (fica de fora do automático) e um bang em aliado.
func parseFlash(string, map[string]bool) (highlight.Match, error) {
	return highlight.Match{Map: "de_mirage", TickRate: 64, Names: map[string]string{lobo: "lobo_ingame", gata: "gata_ingame"},
		Slots:  map[string]int{lobo: 2, gata: 3},
		Rounds: []highlight.Round{{Num: 3, StartTick: 500, EndTick: 9000, Winner: "T"}},
		Kills: []highlight.Kill{{Tick: 1000, Round: 3, Killer: lobo, Victim: "x", Weapon: "AK-47"},
			{Tick: 1100, Round: 3, Killer: lobo, Victim: "y", Weapon: "AK-47"}},
		Flashes: []highlight.Flash{{Tick: 5000, Round: 3, Thrower: lobo, Victim: gata, Secs: 3.5}},
	}, nil
}

func TestRenderRequest(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenState(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, stu := &catSite{}, &studio{}
	var boards []bnfapi.Status
	r := &Runner{Site: s, Steam: steam{}, GC: resolver{}, Fetch: &fetcher{}, Studio: stu, State: st, Work: dir, Parse: parseFlash,
		Report: func(_ context.Context, b bnfapi.Status) error { boards = append(boards, b); return nil }}
	ctx := context.Background()
	pack := map[string]string{lobo: "Lobo", gata: "Gata"}

	// A partida automática manda o catálogo inteiro, mesmo sem lance bom para gravar.
	if err := r.process(ctx, Job{Code: codeA, Steam64: lobo}, pack); err != nil {
		t.Fatal(err)
	}
	if len(s.catalogs) != 1 || s.catalogs[0].Match != "3001" || s.catalogs[0].Code != codeA {
		t.Fatalf("catálogo: %+v", s.catalogs)
	}
	var bang, twoK bnfapi.CatalogMoment
	for _, mo := range s.catalogs[0].Moments {
		switch mo.Kind {
		case highlight.KindFail:
			bang = mo
		default:
			twoK = mo
		}
	}
	if bang.Key == "" || twoK.Key == "" || bang.Steam64 != lobo || twoK.Kills != 2 {
		t.Fatalf("faltou lance no catálogo: %+v", s.catalogs[0].Moments)
	}
	if stu.recorded != 0 {
		t.Fatal("gravou sem ninguém pedir")
	}

	// Alguém pede o bang: grava só ele, com Request, e a barra passa pelas etapas.
	s.renders = []bnfapi.Render{{Key: bang.Key, Code: codeA, Match: "3001"}, {Key: "3001:x:r9:1", Code: codeA, Match: "3001"}}
	r.Discover(ctx)
	if !r.drainRenders(ctx, pack) {
		t.Fatal("não pegou os pedidos")
	}
	if stu.recorded != 1 || len(s.uploads) != 1 || s.uploads[0].Key != bang.Key || !s.uploads[0].Request {
		t.Fatalf("gravou %d, mandou %+v", stu.recorded, s.uploads)
	}
	if s.failed["3001:x:r9:1"] == "" {
		t.Fatalf("o lance que não existe devia voltar como falha: %v", s.failed)
	}
	stages := map[string]bool{}
	for _, b := range boards {
		if b.Job != nil && b.Job.Key == bang.Key {
			stages[b.Job.Stage] = true
		}
	}
	for _, want := range []string{StageRead, StageOpen, StageRecord, StageSend} {
		if !stages[want] {
			t.Errorf("a barra não passou por %q: %v", want, stages)
		}
	}
	if last := boards[len(boards)-1]; last.Job != nil {
		t.Errorf("a barra ficou presa depois de acabar: %+v", last.Job)
	}
	// Já resolvido: não grava de novo enquanto o site ainda manda o pedido.
	r.drainRenders(ctx, pack)
	if stu.recorded != 1 {
		t.Fatal("regravou o mesmo pedido")
	}
}

// O backlog grava, com a máquina livre, os lances das demos do disco e guarda em prontos/, sem
// mandar ao site. O pedido de um lance pronto só sobe o arquivo.
func TestBacklog(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenState(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "demos"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "demos", codeA+".dem"), []byte("demo"), 0o644)
	s, stu := &catSite{}, &studio{}
	var boards []bnfapi.Status
	r := &Runner{Site: s, Steam: steam{}, GC: resolver{}, Fetch: &fetcher{}, Studio: stu, State: st, Work: dir, Parse: parseFlash,
		BacklogMax: 1 << 30, BacklogFree: 1,
		Report: func(_ context.Context, b bnfapi.Status) error { boards = append(boards, b); return nil }}
	ctx := context.Background()
	pack := map[string]string{lobo: "Lobo", gata: "Gata"}

	// Desligado: não grava nada.
	r.BacklogMax = 0
	if r.Backlog(ctx, pack) {
		t.Fatal("gravou com o backlog desligado")
	}
	r.BacklogMax = 1 << 30
	// Ligado: os dois lances (o 2K e o bang), um por vez, e depois para.
	for i := range 2 {
		if !r.Backlog(ctx, pack) {
			t.Fatalf("parou no lance %d", i+1)
		}
	}
	if r.Backlog(ctx, pack) {
		t.Fatal("gravou um lance a mais")
	}
	if stu.recorded != 2 || len(s.uploads) != 0 {
		t.Fatalf("gravou %d, mandou %d", stu.recorded, len(s.uploads))
	}
	for _, b := range boards {
		if b.Job != nil {
			t.Fatalf("o backlog mostrou barra: %+v", b.Job)
		}
	}
	keys, _ := filepath.Glob(filepath.Join(dir, "prontos", "*.json"))
	if len(keys) != 2 {
		t.Fatalf("prontos: %v", keys)
	}
	// O pedido de um lance pronto só sobe o arquivo, sem gravar de novo, e tira de prontos/.
	key := codeA + ":" + lobo + ":r3:5000"
	if _, _, ok := r.ready(key); !ok {
		t.Fatalf("o bang não está pronto (%v)", keys)
	}
	if err := r.Render(ctx, bnfapi.Render{Key: key, Code: codeA, Match: codeA}, pack); err != nil {
		t.Fatal(err)
	}
	if stu.recorded != 2 || len(s.uploads) != 1 || s.uploads[0].Key != key || !s.uploads[0].Request {
		t.Fatalf("gravou %d, mandou %+v", stu.recorded, s.uploads)
	}
	if _, _, ok := r.ready(key); ok || !st.HasClip(key) {
		t.Fatal("o lance mandado ficou em prontos/")
	}
	// A demo saiu do disco e a pasta passou do teto: o que sobrou dela é apagado.
	os.Remove(filepath.Join(dir, "demos", codeA+".dem"))
	r.BacklogMax = 1
	r.Backlog(ctx, pack)
	if keys, _ := filepath.Glob(filepath.Join(dir, "prontos", "*")); len(keys) != 0 {
		t.Fatalf("sobrou em prontos/: %v", keys)
	}
}
