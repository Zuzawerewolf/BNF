package web

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

// Regra: quem está fora do ranking ("fora_do_ranking" no friends.json) só aparece na página das
// partidas que jogou, sem link de membro, no próprio perfil (clipes dele inclusive) e no time de
// uma partida do pódio "Melhores partidas" da home, também sem link. Nenhuma outra página cita o nome:
// nem o feed da home, nem o "Com quem joga" dos outros, nem mapas, /pro, ranks ou fatos.
func TestForaDoRankingSoNaPartidaENoPerfil(t *testing.T) {
	const nome = "Zebedeu"
	w := fake.New(now)
	w.Players[fake.ID(4)].Friend.Nome = nome
	w.Players[fake.ID(4)].Friend.ForaDoRanking = true
	// Uma partida com alguém da matilha (Charlie) e ele no mesmo time, com ace dele, e uma só dele.
	w.AddGame(now, fake.Game{ID: "mista-1", Map: "de_ancient", Source: "matchmaking", Ago: 20 * time.Minute,
		Mine: 13, Them: 4, Team: []int{3, 4}, Kills: map[int]int{3: 12, 4: 31}, Aces: map[int]int{4: 1}})
	w.AddGame(now, fake.Game{ID: "so-ele-1", Map: "de_anubis", Source: "matchmaking", Ago: 10 * time.Minute,
		Mine: 13, Them: 9, Team: []int{4}, Kills: map[int]int{4: 26}})
	for i := range 5 {
		// Jogos o bastante para a dupla Charlie + ele contar em duplas e no "Com quem joga".
		w.AddGame(now, fake.Game{ID: fmt.Sprintf("mista-%d", i+2), Map: "de_ancient", Source: "matchmaking",
			Ago: time.Duration(40+i) * time.Minute, Mine: 13, Them: 7, Team: []int{3, 4}, Kills: map[int]int{3: 15, 4: 20}})
	}
	snap := w.Snapshot(now)
	// Um clipe dele, que também é o clip da semana: só o perfil pode mostrar.
	zc := allstar.Clip{ID: "zeb-clip", Title: "Ace dele", SteamID: fake.ID(4), URL: "https://allstar.gg/clip?clip=zeb-clip",
		CreatedAt: now.Add(-time.Hour), Play: 80, Match: "mista-1"}
	snap.Clips = []allstar.Clip{zc}
	snap.Week = &allstar.Week{Clip: zc, Latest: []allstar.Clip{zc}, From: now.Add(-7 * 24 * time.Hour), To: now}
	v := stats.Build(snap, now)

	for _, it := range v.Feed {
		for _, fp := range it.Players {
			if fp.ID == fake.ID(4) {
				t.Fatalf("ele ficou no feed: %+v", it)
			}
		}
		if it.MatchID == "so-ele-1" {
			t.Fatal("a partida só dele tinha que sair do feed")
		}
	}
	if !hasFeed(v, "mista-1") {
		t.Fatal("a partida com alguém da matilha continua no feed, só sem ele")
	}
	for _, d := range v.Duos {
		if d.A == fake.ID(4) || d.B == fake.ID(4) {
			t.Fatalf("ele ficou nas duplas: %+v", d)
		}
	}
	for _, p := range v.Players {
		for _, m := range p.Mates {
			if m.ID == fake.ID(4) {
				t.Fatalf("ele ficou no \"Com quem joga\" de %s", p.Name)
			}
		}
	}
	if me := v.ByID[fake.ID(4)]; len(me.Mates) == 0 || me.Mates[0].ID != fake.ID(3) {
		t.Fatalf("no próprio perfil ele continua vendo com quem joga: %+v", me.Mates)
	}

	s, err := New("https://exemplo.test", "BadNewsFursapp", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(v, now); err != nil {
		t.Fatal(err)
	}
	own := "/player/" + fake.ID(4)
	var sawOwn, sawMatch bool
	for path, a := range *s.pages.Load() {
		body := string(a.body)
		if path == "/" {
			// Na home, só o time da partida no pódio "Melhores partidas" pode citar, sem link.
			body = withoutSquad(body)
		}
		if !strings.Contains(body, nome) {
			continue
		}
		switch {
		case path == own:
			sawOwn = true
		case strings.HasPrefix(path, "/partida/"):
			sawMatch = true
			if strings.Contains(body, `href="`+own+`"`) {
				t.Errorf("%s: na partida o nome dele não é link de membro", path)
			}
		default:
			i := strings.Index(body, nome)
			t.Errorf("%s cita %s: ...%s...", path, nome, body[max(0, i-120):min(len(body), i+60)])
		}
	}
	if !sawOwn || !sawMatch {
		t.Fatalf("o perfil dele (%v) e a página da partida (%v) continuam com o nome", sawOwn, sawMatch)
	}
	for _, id := range []string{"mista-1", "so-ele-1"} {
		if (*s.pages.Load())["/partida/"+id] == nil {
			t.Errorf("a página da partida %s tinha que continuar existindo", id)
		}
	}
}

func hasFeed(v *stats.View, id string) bool {
	for _, it := range v.Feed {
		if it.MatchID == id {
			return true
		}
	}
	return false
}

// withoutSquad tira da home o painel "Melhores partidas", o único lugar dela que mostra o time inteiro.
func withoutSquad(body string) string {
	i := strings.Index(body, `class="podsw-panel podsw-squad"`)
	if i < 0 {
		return body
	}
	j := strings.Index(body[i:], `podsw-note`)
	if j < 0 {
		return body
	}
	return body[:i] + body[i+j:]
}

// Regra: no pódio "Melhores partidas", quem está fora do ranking conta para o mínimo de 3 e o
// cartão mostra o time inteiro da partida completa: membro no ranking com link e ganho, fora do
// ranking sem link e com ganho, quem é de fora sem link e sem número. O time adversário não entra.
func TestHomeSquadTimeInteiro(t *testing.T) {
	w := fake.New(now)
	w.Players[fake.ID(4)].Friend.Nome = "Zebedeu"
	w.Players[fake.ID(4)].Friend.ForaDoRanking = true
	team := []int{1, 2, 4}
	ranks := map[string]float64{"sq-0": 10000, "sq-1": 10100, "sq-2": 10300, "sq-3": 10350}
	for i, id := range []string{"sq-0", "sq-1", "sq-2", "sq-3"} {
		w.AddGame(now, fake.Game{ID: id, Map: "de_mirage", Source: "matchmaking", Ago: time.Duration(200-50*i) * time.Hour,
			Mine: 13, Them: 7, Team: team, Kills: map[int]int{1: 20, 2: 18, 4: 15}})
	}
	snap := w.Snapshot(now)
	for _, n := range team {
		for i := range snap.Entries[fake.ID(n)].Profile.RecentMatches {
			m := &snap.Entries[fake.ID(n)].Profile.RecentMatches[i]
			if r, ok := ranks[m.ID]; ok {
				m.Rank = &r
			}
		}
	}
	snap.Boards = map[string]store.MatchBoard{"sq-2": {ID: "sq-2", Players: []store.BoardPlayer{
		{ID: fake.ID(1), Team: 2, Kills: 20}, {ID: fake.ID(2), Team: 2, Kills: 18}, {ID: fake.ID(4), Team: 2, Kills: 15},
		{ID: "76561198000000901", Name: "Visitante<Um>", Team: 2, Kills: 11}, {ID: "76561198000000902", Name: "Visitante Dois", Team: 2},
		{ID: "76561198000000903", Name: "Rival Um", Team: 3, Kills: 30}, {ID: "76561198000000904", Name: "Rival Dois", Team: 3},
	}}}
	s := site(t)
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/").Body.String()
	i := strings.Index(body, `class="podsw-panel podsw-squad"`)
	if i < 0 {
		t.Fatal("com Zebedeu contando, as três partidas entram e o pódio aparece")
	}
	squad := body[i:]
	squad = squad[:strings.Index(squad, `podsw-note`)]
	card := squad[strings.Index(squad, `<div class="card pod pod-sq`):strings.Index(squad, `/partida/sq-2`)]
	for _, want := range []string{
		`<a class="av sq-mem" href="/player/` + fake.ID(1) + `"`,
		`<span class="av sq-mem" title="Zebedeu"`,
		`<span class="av sq-out" title="Visitante&lt;Um&gt; (de fora da matilha)"`,
		`<span class="sq-mem">Zebedeu <small>&#43;200</small></span>`,
		`<span class="sq-out">Visitante Dois</span>`,
	} {
		if !strings.Contains(card, want) {
			t.Errorf("cartão da sq-2 sem %q:\n%s", want, card)
		}
	}
	if strings.Contains(squad, "Rival") || strings.Contains(squad, `href="/player/`+fake.ID(4)+`"`) {
		t.Error("time adversário no cartão, ou link de membro para quem está fora do ranking")
	}
	if !strings.Contains(squad, "3 da matilha") || !strings.Contains(body, "esteja ou não no ranking") {
		t.Error("o cartão conta os 3 da matilha e a nota explica que vale quem está fora do ranking")
	}
}

// Regra: os clipes de quem está fora do ranking (do Allstar e mandados à mão) saem de /clips, dos
// clipes da semana da home e do clip da semana; ficam só no perfil dele, com a view contando e o
// envio voltando para o perfil. Se o clip da semana é dele, vale o melhor dos outros na janela.
func TestClipesForaDoRankingSoNoPerfil(t *testing.T) {
	const nome = "Zebedeu"
	w := fake.New(now)
	w.Players[fake.ID(4)].Friend.Nome = nome
	w.Players[fake.ID(4)].Friend.ForaDoRanking = true
	snap := w.Snapshot(now)
	clip := func(id string, n int, play float64) allstar.Clip {
		return allstar.Clip{ID: id, Title: "Jogada " + id, SteamID: fake.ID(n), URL: "https://allstar.gg/clip?clip=" + id,
			Thumb: "https://media.allstar.gg/" + id + ".jpg", CreatedAt: now.Add(-2 * time.Hour), Play: play}
	}
	zeb, alfa := clip("zeb1", 4, 90), clip("alfa1", 1, 40)
	snap.Clips = []allstar.Clip{zeb, alfa}
	snap.Week = &allstar.Week{Clip: zeb, Latest: []allstar.Clip{zeb, alfa}, From: now.Add(-7 * 24 * time.Hour), To: now}
	v := stats.Build(snap, now)
	if v.Week == nil || v.Week.Clip.ID != "alfa1" || len(v.Week.Latest) != 1 {
		t.Fatalf("clip da semana sem ele: %+v", v.Week)
	}
	for _, c := range v.Clips {
		if c.SteamID == fake.ID(4) {
			t.Fatal("o clipe dele ficou em View.Clips")
		}
	}

	st, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sub, err := st.Add(subs.Clip{SteamID: fake.ID(4), Title: "Clipe mandado", Link: "https://allstar.gg/clip?clip=zebsub"}, nil, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New("https://exemplo.test", "BadNewsFursapp", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	s.Subs = st
	if err := s.Update(v, now); err != nil {
		t.Fatal(err)
	}
	pages := *s.pages.Load()
	for _, path := range []string{"/", "/clips"} {
		body := string(pages[path].body)
		for _, bad := range []string{nome, "zeb1", sub.ID} {
			if strings.Contains(body, bad) {
				t.Errorf("%s cita %q", path, bad)
			}
		}
	}
	if !strings.Contains(string(pages["/clips"].body), "alfa1") {
		t.Error("o clipe do Alfa continua em /clips")
	}
	own := string(pages["/player/"+fake.ID(4)].body)
	if !strings.Contains(own, `id="c-zeb1"`) || !strings.Contains(own, `id="m-`+sub.ID+`"`) {
		t.Error("no perfil dele ficam os clipes dele, do Allstar e o mandado")
	}
	if !s.knownClip("c-zeb1") || !s.knownClip("m-"+sub.ID) {
		t.Error("a view dos clipes dele continua contando")
	}
	if got := SubPath(v, sub); got != "/player/"+fake.ID(4)+"#m-"+sub.ID {
		t.Errorf("o envio dele volta para o perfil: %s", got)
	}
	if got := SubPath(v, subs.Clip{ID: "x", SteamID: fake.ID(1)}); got != "/clips#m-x" {
		t.Errorf("o envio de quem está no ranking volta para /clips: %s", got)
	}
}
