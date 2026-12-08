package store_test

import (
	"context"
	"github.com/Zuzawerewolf/BNF/internal/prices"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/steam"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

func refresher(t *testing.T, w *fake.World) *store.Refresher {
	t.Helper()
	ls, ss := w.Leetify(), fake.Steam()
	t.Cleanup(ls.Close)
	t.Cleanup(ss.Close)
	lc := leetify.NewClient(fake.Key)
	lc.BaseURL, lc.MinGap = ls.URL, 0
	sc := steam.NewClient(fake.SteamKey)
	sc.BaseURL, sc.CommunityURL = ss.URL, ss.URL
	return &store.Refresher{Leetify: lc, Steam: sc, Friends: w.Friends(),
		CachePath: filepath.Join(t.TempDir(), "cache.json"), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestRefreshStatuses(t *testing.T) {
	w := fake.New(time.Now())
	r := refresher(t, w)
	s := r.Refresh(context.Background())

	want := map[string]leetify.Status{
		fake.ID(1): leetify.StatusOK, fake.ID(5): leetify.StatusOK,
		fake.ID(6): leetify.StatusPrivate, fake.ID(7): leetify.StatusNotFound,
	}
	for id, st := range want {
		if got := s.Entries[id].Status; got != st {
			t.Errorf("%s: status %q, queria %q", id, got, st)
		}
	}
	if s.Entries[fake.ID(6)].Profile != nil {
		t.Error("perfil privado não pode guardar dado")
	}
	if n := len(s.Entries[fake.ID(1)].Matches); n != 6 {
		t.Errorf("Alfa: %d partidas, queria 6", n)
	}
	if p := s.Steam[fake.ID(1)]; p.PersonaName == "" || p.AvatarMedium == "" {
		t.Errorf("steam sem nome ou avatar: %+v", p)
	}
	if w.BadKey.Load() != 0 {
		t.Error("cliente mandou a chave errada")
	}
	// Quem não tem Leetify também ganha os números da Steam.
	if c := s.SteamStats[fake.ID(7)]; !c.HasStats || !c.HasTime || c.Kills != fake.SteamStats(fake.ID(7)).Kills {
		t.Errorf("steam stats de quem não tem Leetify: %+v", c)
	}
	if g := s.Games[fake.ID(7)]; len(g) != 2 || g[1].Name != "VRChat" {
		t.Errorf("jogos recentes: %+v", g)
	}
	if d := s.Playtime[fake.ID(1)]; len(d) != 1 || d[0].Min != fake.SteamStats(fake.ID(1)).Minutes {
		t.Errorf("horas do dia: %+v", d)
	}
	if inv := s.Inventory[fake.ID(1)]; len(inv.Knives) != 1 || inv.Veteran != 10 || len(inv.Premier) != 1 || inv.Premier[0] != 2 {
		t.Errorf("inventário: %+v", inv)
	}
	if inv := s.Inventory[fake.ID(1)]; len(inv.Skins) != 2 {
		t.Errorf("skins vendáveis: %+v", inv.Skins)
	}
	if n := len(s.Inventory); n != 6 {
		t.Errorf("lê no máximo 6 inventários por busca, leu %d", n)
	}
	// Na busca seguinte, dentro da hora, a Steam não é chamada de novo.
	at := s.SteamStatsAt
	if s2 := r.Refresh(context.Background()); !s2.SteamStatsAt.Equal(at) {
		t.Error("buscou horas e carreira de novo antes de uma hora")
	}
}

func TestRefreshRetriesOn429(t *testing.T) {
	w := fake.New(time.Now())
	w.FailOnce[fake.ID(2)] = true
	r := refresher(t, w)
	s := r.Refresh(context.Background())
	if s.Entries[fake.ID(2)].Status != leetify.StatusOK {
		t.Fatalf("depois do 429 deveria tentar de novo; status %q", s.Entries[fake.ID(2)].Status)
	}
}

func TestRefreshKeepsFreshCacheOnError(t *testing.T) {
	w := fake.New(time.Now())
	r := refresher(t, w)
	r.Refresh(context.Background())

	w.Mutate(func(w *fake.World) { w.Players[fake.ID(1)].Status = 503 })
	r.Leetify.Attempts = 1
	s := r.Refresh(context.Background())
	e := s.Entries[fake.ID(1)]
	if e.Status != leetify.StatusOK || e.Profile == nil {
		t.Fatalf("com cache de menos de 8 h, erro do Leetify deveria manter o anterior; veio %q", e.Status)
	}
}

func TestPrivateDropsOldData(t *testing.T) {
	w := fake.New(time.Now())
	r := refresher(t, w)
	r.Refresh(context.Background())

	w.Mutate(func(w *fake.World) { w.Players[fake.ID(1)].Profile.PrivacyMode = "private" })
	s := r.Refresh(context.Background())
	if e := s.Entries[fake.ID(1)]; e.Status != leetify.StatusPrivate || e.Profile != nil || e.Matches != nil {
		t.Fatalf("perfil que virou privado precisa sumir: %+v", e)
	}
}

func TestSaveLoadExpire(t *testing.T) {
	w := fake.New(time.Now())
	r := refresher(t, w)
	s := r.Refresh(context.Background())

	got, err := store.Load(r.CachePath, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != len(s.Entries) || got.Entries[fake.ID(1)].Profile == nil {
		t.Fatal("cache salvo não voltou igual")
	}

	old, err := store.Load(r.CachePath, time.Now().Add(store.MaxAge+time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	e := old.Entries[fake.ID(1)]
	if e.Profile != nil || e.Matches != nil || e.Status != leetify.StatusError {
		t.Fatalf("dado com mais de 8 h tem que ser apagado ao carregar: %+v", e)
	}
}

func TestTrimOutcomeAndOrder(t *testing.T) {
	r := func(v float64) *float64 { return &v }
	ms := []leetify.Match{
		{ID: "a", FinishedAt: "2026-01-01T10:00:00Z", TeamScores: []leetify.TeamScore{{TeamNumber: 2, Score: 13}, {TeamNumber: 3, Score: 5}},
			Stats: []leetify.MatchPlayerStats{{Steam64ID: "me", InitialTeamNumber: 3, TotalKills: 10, LeetifyRating: r(0.1)}}},
		{ID: "b", FinishedAt: "2026-01-02T10:00:00Z", TeamScores: []leetify.TeamScore{{TeamNumber: 2, Score: 13}, {TeamNumber: 3, Score: 5}},
			Stats: []leetify.MatchPlayerStats{{Steam64ID: "me", InitialTeamNumber: 2}}},
		{ID: "c", FinishedAt: "2026-01-03T10:00:00Z", Stats: []leetify.MatchPlayerStats{{Steam64ID: "outro"}}},
		{ID: "d", FinishedAt: "lixo", Stats: []leetify.MatchPlayerStats{{Steam64ID: "me"}}},
	}
	got := store.Trim(ms, "me", map[string]string{"b": "tie"})
	if len(got) != 2 {
		t.Fatalf("queria 2 partidas, veio %d", len(got))
	}
	if got[0].ID != "b" || got[1].ID != "a" {
		t.Errorf("ordem errada: %s, %s", got[0].ID, got[1].ID)
	}
	if got[0].Outcome != "tie" {
		t.Errorf("outcome do perfil tem prioridade; veio %q", got[0].Outcome)
	}
	if got[1].Outcome != "loss" || got[1].MyScore != 5 || got[1].TheirScore != 13 {
		t.Errorf("placar pelo time inicial errado: %+v", got[1])
	}
}

func TestRefreshKeepsRosterClipsWhenAllstarFails(t *testing.T) {
	w := fake.New(time.Now())
	r := refresher(t, w)
	ac := allstar.NewClient()
	ac.Endpoint = "http://127.0.0.1:1/graphql"
	ac.HTTP = &http.Client{Timeout: 200 * time.Millisecond}
	r.Allstar = ac
	r.Seed(&store.Snapshot{
		Entries: map[string]*store.Entry{},
		Clips: []allstar.Clip{
			{ID: "a", SteamID: fake.ID(1), URL: "https://media2.allstar.gg/a.mp4", Title: "Ace"},
			{ID: "fora", SteamID: "76561198000000999", URL: "https://media2.allstar.gg/z.mp4", Title: "Fora"},
		},
		ClipsAt: time.Now().UTC(),
	})
	s := r.Refresh(context.Background())
	if len(s.Clips) != 1 || s.Clips[0].ID != "a" {
		t.Fatalf("clips: %+v", s.Clips)
	}
}

func TestCompanionsStayOutOfTheGroup(t *testing.T) {
	w := fake.New(time.Now())
	w.Mutate(func(w *fake.World) {
		w.Players[fake.ID(1)].Friend.Nome = "Zuza"
		w.Players[fake.ID(1)].Profile.RecentTeammates = []leetify.Teammate{
			{Steam64ID: fake.ID(2), RecentMatchesCount: 20},
			{Steam64ID: fake.ID(9), RecentMatchesCount: 6},
			{Steam64ID: fake.ID(10), RecentMatchesCount: 1},
			{Steam64ID: "nope", RecentMatchesCount: 9},
		}
	})
	s := refresher(t, w).Refresh(context.Background())
	if len(s.Companions) != 1 || s.Companions[0].Steam64ID != fake.ID(9) || s.Companions[0].Partidas != 6 {
		t.Fatalf("companheiros: %+v", s.Companions)
	}
	if s.Companions[0].Nome != "persona-09" {
		t.Errorf("nome tinha que vir da Steam, veio %q", s.Companions[0].Nome)
	}
	if s.Entries[fake.ID(9)].Status != leetify.StatusNotFound {
		t.Errorf("sem conta no Leetify: %s", s.Entries[fake.ID(9)].Status)
	}
}

func TestInventoryValue(t *testing.T) {
	w := fake.New(time.Now())
	r := refresher(t, w)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/rates" {
			rw.Write([]byte(`{"BRL":5}`))
			return
		}
		rw.Write([]byte(`{"AK-47 | Redline (Field-Tested)":{"starting_at":20},"★ Karambit | Doppler (Factory New)":{"starting_at":1000}}`))
	}))
	defer srv.Close()
	r.Prices = prices.NewClient()
	r.Prices.PricesURL, r.Prices.RatesURL = srv.URL+"/prices", srv.URL+"/rates"
	s := r.Refresh(context.Background())
	wl := s.Wealth[fake.ID(1)]
	if wl.BRL != 5100 || wl.Skins != 2 || len(wl.Top) != 2 || wl.Top[0].BRL != 5000 {
		t.Fatalf("valor: %+v", wl)
	}
}
