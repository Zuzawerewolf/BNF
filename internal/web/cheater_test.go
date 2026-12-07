package web

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

func siteWith(t *testing.T, marking bool, marks map[string]store.Mark) (*Site, *stats.View) {
	t.Helper()
	s, err := New("https://exemplo.test", "aperfeitinhabot", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	s.Marking = marking
	snap := fake.New(now).Snapshot(now)
	snap.Cheaters = marks
	v := stats.Build(snap, now)
	if err := s.Update(v, now); err != nil {
		t.Fatal(err)
	}
	return s, v
}

func TestMarkedMatchLeavesTheCount(t *testing.T) {
	_, base := siteWith(t, false, nil)
	_, v := siteWith(t, false, map[string]store.Mark{"duo-0": {By: "Alfa"}, "duo-1": {By: "Alfa"}})
	a0, a1 := base.ByID[fake.ID(1)], v.ByID[fake.ID(1)]
	if len(a1.Matches) != len(a0.Matches)-2 || len(a1.Excluded) != 2 {
		t.Fatalf("matches %d -> %d, excluded %d", len(a0.Matches), len(a1.Matches), len(a1.Excluded))
	}
	if a0.Aces != 1 || a1.Aces != 0 {
		t.Fatalf("o ace da partida marcada tinha que sair da conta: %d -> %d", a0.Aces, a1.Aces)
	}
	if len(a1.Profile.RecentMatches) != len(a0.Profile.RecentMatches)-2 {
		t.Fatal("RecentMatches (forma, streak) também tem que perder a partida")
	}
	if len(base.Players[0].Profile.RecentMatches) != len(a0.Profile.RecentMatches) {
		t.Fatal("o snapshot compartilhado não pode ser alterado")
	}
	// O Bravo (2) jogou as mesmas partidas; o Delta (4) esteve do outro lado na duo-0.
	if len(v.ByID[fake.ID(2)].Excluded) != 2 || len(v.ByID[fake.ID(4)].Excluded) != 1 {
		t.Fatal("a marca vale para todo mundo que jogou a partida")
	}
	if mi := v.Matches["duo-0"]; mi == nil || !mi.Marked || mi.MarkedBy != "Alfa" || len(mi.Players) != 3 {
		t.Fatalf("MatchInfo: %+v", mi)
	}
	for _, it := range v.Feed {
		if it.MatchID == "duo-0" || it.MatchID == "duo-1" {
			t.Fatalf("o feed ainda tem %s", it.MatchID)
		}
	}
	for _, d := range v.Duos {
		if d.A == fake.ID(1) && d.B == fake.ID(2) && d.Matches != 4 {
			t.Fatalf("a dupla tinha 6 partidas, sem 2 marcadas fica 4, veio %d", d.Matches)
		}
	}
}

func TestCheaterButtonOnlyWithBot(t *testing.T) {
	off, _ := siteWith(t, false, nil)
	if strings.Contains(get(off, "GET", "/player/"+fake.ID(1)).Body.String(), "cheat_") || strings.Contains(get(off, "GET", "/").Body.String(), "cheat_") {
		t.Fatal("sem a bot ligada o botão não pode aparecer")
	}
	on, _ := siteWith(t, true, map[string]store.Mark{"duo-1": {By: "Alfa"}})
	page := get(on, "GET", "/player/"+fake.ID(1)).Body.String()
	for _, want := range []string{
		`href="https://t.me/aperfeitinhabot?start=cheat_duo-0"`, "Tinha cheater?",
		`start=cheat_duo-1`, "Desmarcar", "Marcada por Alfa", "Fora da conta",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("perfil sem %q", want)
		}
	}
	if !strings.Contains(get(on, "GET", "/").Body.String(), "start=cheat_") {
		t.Error("o feed da home também tem o botão")
	}
	if r := get(on, "POST", "/player/"+fake.ID(1)); r.Code != 405 {
		t.Errorf("o site continua só leitura: %d", r.Code)
	}
}

func TestHomeTitlesAndStreakEffects(t *testing.T) {
	s, _ := siteWith(t, false, nil)
	home := get(s, "GET", "/").Body.String()
	for _, want := range []string{"Alfa Supremo", "Bottom Favorito", "É Molodoy ou não é?"} {
		if strings.Count(home, want) != 1 {
			t.Errorf("home deveria ter %q uma vez", want)
		}
	}
	if strings.Index(home, "Alfa Supremo") > strings.Index(home, "Bottom Favorito") || strings.Index(home, "Bottom Favorito") > strings.Index(home, "É Molodoy") {
		t.Error("ordem: 1º, 3º e o texto no fim")
	}
	if !strings.Contains(home, "fx-fire") || !strings.Contains(home, "fx-ice") {
		t.Error("home sem os efeitos de sequência")
	}
	fire := get(s, "GET", "/player/"+fake.ID(1)).Body.String()  // 5 vitórias seguidas
	ice := get(s, "GET", "/player/"+fake.ID(3)).Body.String()   // 12 derrotas seguidas
	other := get(s, "GET", "/player/"+fake.ID(5)).Body.String() // 1 empate
	if !strings.Contains(fire, `class="ring tier-`) || !strings.Contains(fire, "fx-fire") || strings.Contains(fire, "fx-ice") {
		t.Error("perfil com 5 vitórias: fogo na foto")
	}
	if !strings.Contains(ice, "fx-ice") || strings.Contains(ice, "fx-fire") {
		t.Error("perfil com 12 derrotas: gelo na foto")
	}
	if strings.Contains(other, "fx-ice") || strings.Contains(other, "fx-fire") {
		t.Error("sem sequência não tem efeito")
	}
}

func TestCheaterButtonSkipsGuestMatches(t *testing.T) {
	on, v := siteWith(t, true, nil)
	d := pageData{V: v, Bot: "aperfeitinhabot", Marking: true}
	if cheatLink(d, "duo-0") == "" {
		t.Fatal("partida da matilha tem botão")
	}
	if cheatLink(d, "so-do-convidado-1") != "" {
		t.Fatal("partida que a bot não acha não pode ter botão")
	}
	_ = on
}
