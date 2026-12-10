package web

import (
	"io"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/faceit"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

func siteFrom(t *testing.T, snap *store.Snapshot) (*Site, *stats.View) {
	t.Helper()
	s, err := New("https://exemplo.test", "BadNewsFursapp", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	v := stats.Build(snap, now)
	if err := s.Update(v, now); err != nil {
		t.Fatal(err)
	}
	return s, v
}

// between devolve o trecho de body que começa em start e vai até o primeiro end depois dele.
func between(t *testing.T, body, start, end string) string {
	t.Helper()
	i := strings.Index(body, start)
	if i < 0 {
		t.Fatalf("não achei %q na página", start)
	}
	rest := body[i:]
	if j := strings.Index(rest, end); j >= 0 {
		return rest[:j]
	}
	return rest
}

var (
	homeRow  = regexp.MustCompile(`(?s)<a class="row[^"]*" href="/player/(\d+)">.*?<span class="val">([^<]*)<small>nota`)
	notaKPI  = regexp.MustCompile(`Nota do Grupo <span class="tag ours">` + regexp.QuoteMeta(stats.Version) + `</span></span><span class="v">([^<]*)<`)
	faceitKP = regexp.MustCompile(`<span class="k">FACEIT Elo</span><span class="v">([^<]*)<`)
)

// Regra: a home e o perfil saem da mesma atualização, com a mesma nota. Diferença entre as
// duas só aparece quando um cache entrega páginas de atualizações diferentes (veja htmlCache).
func TestHomeAndProfileSameNota(t *testing.T) {
	s, v := siteFrom(t, fake.New(now).Snapshot(now))
	home := between(t, get(s, "GET", "/").Body.String(), `aria-labelledby="h-todos"`, "</section>")
	rows := homeRow.FindAllStringSubmatch(home, -1)
	if len(rows) != len(v.Ranked()) {
		t.Fatalf("%d linhas em A matilha toda, queria %d", len(rows), len(v.Ranked()))
	}
	for _, r := range rows {
		m := notaKPI.FindStringSubmatch(get(s, "GET", "/player/"+r[1]).Body.String())
		want := FormatPtr(v.ByID[r[1]].ScoreValue(), stats.UnitPlain, 1)
		if m == nil || m[1] != r[2] || r[2] != want {
			t.Errorf("%s: home %q, perfil %v, nota %q", v.ByID[r[1]].Name, r[2], m, want)
		}
	}
}

// Regra: o HTML não pode ficar guardado em cache sem confirmar com o servidor. Antes, com
// s-maxage=120 e stale-while-revalidate=600, o proxy entregava a home velha na primeira visita
// depois de 2 minutos (e por até 12), enquanto o perfil, aberto pouco, vinha novo. Agora toda
// visita confirma pelo ETag: igual dá 304, e depois de uma atualização já vem a nota nova.
func TestHTMLAlwaysRevalidates(t *testing.T) {
	w := fake.New(now)
	s, v := siteFrom(t, w.Snapshot(now))
	for _, p := range []string{"/", "/ranks", "/nota", "/player/" + fake.ID(2)} {
		cc := get(s, "GET", p).Header().Get("Cache-Control")
		if cc != "public, no-cache, stale-if-error=86400" {
			t.Errorf("%s: Cache-Control %q; queria confirmação a cada visita (no-cache, sem s-maxage nem stale-while-revalidate) e cópia velha só se a origem cair (stale-if-error)", p, cc)
		}
	}
	first := get(s, "GET", "/")
	etag := first.Header().Get("ETag")
	if r := get(s, "GET", "/", "If-None-Match", etag); r.Code != 304 {
		t.Fatalf("sem mudança, a confirmação devia dar 304; deu %d", r.Code)
	}
	before := FormatPtr(v.ByID[fake.ID(2)].ScoreValue(), stats.UnitPlain, 1)

	// Nova atualização com a nota do Bravo diferente.
	snap := w.Snapshot(now)
	cp := *snap.Entries[fake.ID(2)].Profile
	cp.Ranks.Premier = ptrf(29000)
	snap.Entries[fake.ID(2)].Profile = &cp
	v2 := stats.Build(snap, now.Add(time.Minute))
	if err := s.Update(v2, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	after := FormatPtr(v2.ByID[fake.ID(2)].ScoreValue(), stats.UnitPlain, 1)
	if after == before {
		t.Fatalf("a nota do Bravo devia mudar com o Premier novo; ficou %s", after)
	}
	r := get(s, "GET", "/", "If-None-Match", etag)
	if r.Code != 200 {
		t.Fatalf("depois da atualização, a confirmação com o ETag velho devia trazer a página nova; deu %d", r.Code)
	}
	home := between(t, r.Body.String(), `aria-labelledby="h-todos"`, "</section>")
	if !strings.Contains(home, `<span class="val">`+after+`<small>nota`) {
		t.Errorf("a home confirmada não trouxe a nota nova %s do Bravo", after)
	}
}

func ptrf(v float64) *float64 { return &v }

// Regra: o card "FACEIT Elo" do topo do perfil usa o mesmo número da seção "Na FACEIT" (FACEIT
// Data API) e só cai no ranks.faceit_elo do Leetify quando a FACEIT não tem o dado.
func TestProfileFaceitEloFromAPI(t *testing.T) {
	snap := fake.New(now).Snapshot(now)
	cp := *snap.Entries[fake.ID(3)].Profile
	cp.Ranks.FaceitElo = nil
	snap.Entries[fake.ID(3)].Profile = &cp
	snap.Faceit = map[string]faceit.Player{fake.ID(3): {ID: "fc", Nickname: "charlie", Level: 6, Elo: 1234, Expires: now.Add(time.Hour)}}
	s, _ := siteFrom(t, snap)
	body := get(s, "GET", "/player/"+fake.ID(3)).Body.String()
	if m := faceitKP.FindStringSubmatch(body); m == nil || m[1] != "1234" {
		t.Errorf("card FACEIT Elo com a FACEIT Data API: %v, queria 1234", m)
	}
	if !strings.Contains(body, "1.234 Elo") {
		t.Error("a seção Na FACEIT devia mostrar o mesmo Elo")
	}
	// Sem FACEIT Data API, vale o do Leetify (o fake põe 1500 + Premier/100).
	body = get(s, "GET", "/player/"+fake.ID(2)).Body.String()
	if m := faceitKP.FindStringSubmatch(body); m == nil || m[1] != "1682" {
		t.Errorf("card FACEIT Elo sem a FACEIT Data API: %v, queria o ranks.faceit_elo 1682", m)
	}
}

// Regra: quem está com "fora_do_ranking" tem perfil, mas não aparece em A matilha toda, nos
// pódios, nos destaques, nos fatos, em /ranks nem na tabela e no alfa do mapa.
func TestForaDoRankingSite(t *testing.T) {
	snap := fake.New(now).Snapshot(now)
	for i := range snap.Friends {
		if snap.Friends[i].Steam64ID == fake.ID(1) {
			snap.Friends[i].ForaDoRanking = true
		}
	}
	s, v := siteFrom(t, snap)
	link := `href="/player/` + fake.ID(1) + `"`
	home := get(s, "GET", "/").Body.String()
	for _, sec := range []string{`aria-labelledby="h-todos"`, `aria-labelledby="h-podio"`, `aria-labelledby="h-dest"`} {
		if part := between(t, home, sec, "</section>"); strings.Contains(part, link) {
			t.Errorf("Alfa apareceu na seção %s da home", sec)
		}
	}
	if strings.Contains(home, `data-facts`) && strings.Contains(between(t, home, `data-facts`, "</ul>"), link) {
		t.Error("Alfa apareceu nos fatos da home")
	}
	if strings.Contains(get(s, "GET", "/ranks").Body.String(), link) {
		t.Error("Alfa apareceu em /ranks")
	}
	for _, m := range v.Maps {
		if strings.Contains(get(s, "GET", "/mapas/"+m.Map).Body.String(), link) {
			t.Errorf("Alfa apareceu em /mapas/%s", m.Map)
		}
	}
	r := get(s, "GET", "/player/"+fake.ID(1))
	if r.Code != 200 || !strings.Contains(r.Body.String(), "Fora do ranking da matilha") {
		t.Errorf("o perfil do Alfa continua no ar e diz que está fora do ranking; status %d", r.Code)
	}
}
