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
	s, err := New("https://exemplo.test", "BadNewsFursapp", slog.New(slog.NewTextHandler(io.Discard, nil)))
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
		`href="https://t.me/BadNewsFursapp?start=cheat_duo-0"`, "Tinha cheater?",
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
	// Com o evento do FalleN (fallenPod), o 1º do pódio é ele e o Alfa Supremo some.
	first, gone := "Alfa Supremo", "3x Campeão do Major"
	if fallenPod {
		first, gone = gone, first
	}
	for _, want := range []string{first, "Bottom Favorito", "É Molodoy ou não é?"} {
		if strings.Count(home, want) != 1 {
			t.Errorf("home deveria ter %q uma vez", want)
		}
	}
	if strings.Contains(home, gone) {
		t.Errorf("home não deveria ter %q", gone)
	}
	if strings.Index(home, first) > strings.Index(home, "Bottom Favorito") || strings.Index(home, "Bottom Favorito") > strings.Index(home, "É Molodoy") {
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
	d := pageData{V: v, Bot: "BadNewsFursapp", Marking: true}
	if cheatLink(d, "duo-0") == "" {
		t.Fatal("partida da matilha tem botão")
	}
	if cheatLink(d, "so-do-convidado-1") != "" {
		t.Fatal("partida que a bot não acha não pode ter botão")
	}
	_ = on
}

// Regra: a página da partida mostra Preaim e Time to Damage de todo mundo; quem a detecção pegou
// fica riscado, com etiqueta e o número irregular em vermelho. Quem é da matilha nunca, nem com
// números de cheater. O perfil mostra a partida em Fora da conta com o motivo.
func TestPartidaMarksAutoCheater(t *testing.T) {
	snap := fake.New(now).Snapshot(now)
	snap.Boards = map[string]store.MatchBoard{"duo-0": {
		ID: "duo-0", Map: "de_mirage", DataSource: "matchmaking", FinishedAt: now,
		Scores: []store.BoardScore{{Team: 2, Score: 13}, {Team: 3, Score: 7}},
		Players: []store.BoardPlayer{
			{ID: fake.ID(1), Name: "steam_alfa", Team: 2, Kills: 20, Preaim: fakePtr(2.5), Reaction: fakePtr(0.21)},
			{ID: fake.ID(2), Name: "steam_bravo", Team: 2, Kills: 15, Preaim: fakePtr(8.24), Reaction: fakePtr(0.5123)},
			{ID: "76561198000000999", Name: "Fulano", Team: 3, Kills: 30, Rounds: 20, Preaim: fakePtr(3.1), Reaction: fakePtr(0.45)},
		},
	}}
	s, err := New("https://exemplo.test", "BadNewsFursapp", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/partida/duo-0").Body.String()
	for _, want := range []string{
		`<th scope="col">Preaim</th><th scope="col">Time to Damage</th>`,
		"8.2°", "512 ms", // formato do site, a partir dos segundos da API
		`<tr class="cheater">`, `<s>Fulano</s> <small class="tag cheat">cheater</small>`,
		`class="cheat-cell" title="Irregular: Preaim até 3,5°">3.1°`,
		"Detectado automaticamente: Preaim 3.1° de Fulano.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("faltou %q na página da partida", want)
		}
	}
	if n := strings.Count(body, `<tr class="cheater">`); n != 1 {
		t.Errorf("%d linhas riscadas, queria só a de quem não é da matilha", n)
	}
	if n := strings.Count(body, `class="cheat-cell"`); n != 1 {
		t.Errorf("%d células irregulares, queria 1 (o Time to Damage de Fulano está normal e o da matilha não conta)", n)
	}
	if strings.Contains(body, "<s>Alfa</s>") {
		t.Error("quem é da matilha nunca fica riscado")
	}
	prof := get(s, "GET", "/player/"+fake.ID(1)).Body.String()
	if !strings.Contains(prof, "Fora da conta") || !strings.Contains(prof, "Detectado automaticamente: Preaim 3.1° de Fulano.") {
		t.Error("o perfil tinha que listar a partida em Fora da conta com o motivo")
	}
}

// Regra: quem a detecção pegou não é elogiado em "Quem carregou" nem na frase de carregada: vale o
// próximo melhor do time. A regra de Aim mostra a nota do perfil na linha, em vermelho.
func TestPartidaQuemCarregouSkipsCheater(t *testing.T) {
	snap := fake.New(now).Snapshot(now)
	snap.Boards = map[string]store.MatchBoard{"duo-0": {
		ID: "duo-0", Map: "de_mirage", FinishedAt: now, Scores: []store.BoardScore{{Team: 2, Score: 13}, {Team: 3, Score: 7}},
		Players: []store.BoardPlayer{
			{ID: fake.ID(1), Name: "a", Team: 2, Kills: 20, Deaths: 15, Assists: 3, Rounds: 20, Damage: 1800, Rating: fakePtr(0.05)},
			{ID: "76561198000000998", Name: "Mirador", Team: 3, Kills: 34, Deaths: 9, Assists: 6, Rounds: 20, Damage: 3000, Rating: fakePtr(0.3), AimFlag: true, AimRead: true},
			{ID: "76561198000000997", Name: "Beltrano", Team: 3, Kills: 12, Deaths: 16, Assists: 2, Rounds: 20, Damage: 1100, Rating: fakePtr(-0.02), AimRead: true},
		},
	}}
	snap.OppAim = map[string]store.OppAim{"76561198000000998": {Aim: fakePtr(98.4), At: now}}
	s, err := New("https://exemplo.test", "BadNewsFursapp", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(stats.Build(snap, now), now); err != nil {
		t.Fatal(err)
	}
	body := get(s, "GET", "/partida/duo-0").Body.String()
	for _, want := range []string{"Quem carregou", "Beltrano · 12", "Beltrano · -0.02", `<s>Mirador</s>`, `Aim 98 (perfil)`,
		"Aim 98 de Mirador (nota do perfil no Leetify)"} {
		if !strings.Contains(body, want) {
			t.Errorf("faltou %q", want)
		}
	}
	for _, bad := range []string{"Mirador · ", "Mirador fez 34"} {
		if strings.Contains(body, bad) {
			t.Errorf("o cheater foi elogiado: %q", bad)
		}
	}
}
