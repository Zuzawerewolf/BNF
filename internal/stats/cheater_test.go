package stats_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

func cheatPtr(v float64) *float64 { return &v }

// cheatBoard põe a partida completa de duo-0 com Alfa e Bravo no time 2 e os de fora dados. O
// Delta, que no mundo de teste jogou contra, fica fora do board: com ele a partida seria mix.
func cheatBoard(outsiders ...store.BoardPlayer) store.MatchBoard {
	b := store.MatchBoard{ID: "duo-0", Map: "de_mirage", Scores: []store.BoardScore{{Team: 2, Score: 13}, {Team: 3, Score: 7}},
		Players: []store.BoardPlayer{
			// Quem é da matilha nunca é suspeito, nem com números de cheater.
			{ID: fake.ID(1), Name: "steam_alfa", Team: 2, Rounds: 20, Preaim: cheatPtr(1.5), Reaction: cheatPtr(0.2), AimFlag: true},
			{ID: fake.ID(2), Name: "steam_bravo", Team: 2, Rounds: 20, Preaim: cheatPtr(9), Reaction: cheatPtr(0.5)},
		}}
	b.Players = append(b.Players, outsiders...)
	return b
}

// Regra: quem joga do lado da matilha nunca é suspeito, convidado incluído, e mix (matilha nos dois
// times) não tem detecção. Os números são de cheater nos dois casos.
func TestAutoCheaterOnlyAgainstThePack(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	cheat := func(team int) store.BoardPlayer {
		return store.BoardPlayer{ID: "76561198000000999", Name: "Fulano", Team: team, Rounds: 20,
			Preaim: cheatPtr(1), Reaction: cheatPtr(0.1), AimFlag: true, AimRead: true}
	}
	delta := store.BoardPlayer{ID: fake.ID(4), Name: "steam_delta", Team: 3, Rounds: 20}
	cases := []struct {
		name  string
		board store.MatchBoard
		out   bool
	}{
		{"adversário", cheatBoard(cheat(3)), true},
		{"do lado da matilha", cheatBoard(cheat(2)), false},
		{"mix, do outro lado", cheatBoard(delta, cheat(3)), false},
		{"mix, do lado do Alfa", cheatBoard(delta, cheat(2)), false},
	}
	for _, c := range cases {
		snap := fake.New(now).Snapshot(now)
		snap.Boards = map[string]store.MatchBoard{"duo-0": c.board}
		v := stats.Build(snap, now)
		if got := v.Matches["duo-0"].Out(); got != c.out {
			t.Errorf("%s: fora da conta = %v, queria %v", c.name, got, c.out)
		}
		// Sem detecção possível, a partida não espera a nota de Aim de ninguém.
		c.board.Players[len(c.board.Players)-1].AimRead = false
		if got := stats.DetectionPending(v, map[string]store.MatchBoard{"duo-0": c.board}, "duo-0"); got != c.out {
			t.Errorf("%s: detecção pendente = %v, queria %v", c.name, got, c.out)
		}
	}
}

func hasMatch(ms []store.PlayerMatch, id string) bool {
	return slices.ContainsFunc(ms, func(m store.PlayerMatch) bool { return m.ID == id })
}

// Regra: alguém de fora da matilha com Preaim até 3,5° ou Time to Damage até 350 ms, em pelo menos
// 10 rounds, ou com a marca de Aim do perfil (AimFlag, posta pelo refresh) tira a partida da conta,
// como a marca manual. Zero, ausente e NaN são falta de dado.
func TestAutoCheaterTakesMatchOut(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		p    store.BoardPlayer
		out  bool
	}{
		{"preaim no limite", store.BoardPlayer{Rounds: 10, Preaim: cheatPtr(3.5), Reaction: cheatPtr(0.6)}, true},
		{"preaim de 4 já não marca", store.BoardPlayer{Rounds: 10, Preaim: cheatPtr(4), Reaction: cheatPtr(0.6)}, false},
		{"ttd no limite", store.BoardPlayer{Rounds: 10, Preaim: cheatPtr(9), Reaction: cheatPtr(0.35)}, true},
		{"ttd de 360 ms já não marca", store.BoardPlayer{Rounds: 10, Preaim: cheatPtr(9), Reaction: cheatPtr(0.36)}, false},
		{"acima dos dois", store.BoardPlayer{Rounds: 20, Preaim: cheatPtr(3.55), Reaction: cheatPtr(0.351)}, false},
		{"poucos rounds", store.BoardPlayer{Rounds: 9, Preaim: cheatPtr(1), Reaction: cheatPtr(0.1)}, false},
		{"aim do perfil", store.BoardPlayer{Rounds: 3, Preaim: cheatPtr(9), AimFlag: true}, true},
		{"zero e NaN", store.BoardPlayer{Rounds: 20, Preaim: cheatPtr(0), Reaction: cheatPtr(math.NaN())}, false},
		{"sem dado", store.BoardPlayer{}, false},
	}
	for _, c := range cases {
		snap := fake.New(now).Snapshot(now)
		c.p.ID, c.p.Name, c.p.Team = "76561198000000999", "fora<x>", 3
		snap.Boards = map[string]store.MatchBoard{"duo-0": cheatBoard(c.p)}
		v := stats.Build(snap, now)
		alfa, mi := v.ByID[fake.ID(1)], v.Matches["duo-0"]
		if got := hasMatch(alfa.Excluded, "duo-0"); got != c.out || hasMatch(alfa.Matches, "duo-0") == c.out {
			t.Errorf("%s: fora da conta = %v, queria %v", c.name, got, c.out)
		}
		// duo-0 tem a matilha dos dois lados (Delta jogou contra), então vira dois itens.
		if c.out != mi.Out() || c.out != (len(v.OutFeed) == 2) || slices.ContainsFunc(v.Feed, func(it stats.FeedItem) bool { return it.MatchID == "duo-0" }) == c.out {
			t.Errorf("%s: MatchInfo.Out = %v, OutFeed = %d", c.name, mi.Out(), len(v.OutFeed))
		}
		for _, s := range mi.Auto {
			if s.ID != c.p.ID {
				t.Errorf("%s: quem é da matilha virou suspeito: %+v", c.name, s)
			}
		}
	}

	snap := fake.New(now).Snapshot(now)
	snap.Boards = map[string]store.MatchBoard{"duo-0": cheatBoard(store.BoardPlayer{ID: "76561198000000999", Name: "Fulano", Team: 3, Rounds: 20, Preaim: cheatPtr(3.12), Reaction: cheatPtr(0.25)})}
	mi := stats.Build(snap, now).Matches["duo-0"]
	if got, want := mi.AutoText(), "Preaim 3.1° e Time to Damage 250 ms de Fulano"; got != want {
		t.Errorf("AutoText = %q, queria %q", got, want)
	}
}

// Regra: o board guarda só a marca de Aim; o número aparece enquanto o cache do perfil (OppAim, 8 h)
// vale, e depois a página e a bot dizem "Aim ≥ 97".
func TestAutoCheaterAimNumberExpires(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	snap := fake.New(now).Snapshot(now)
	snap.Boards = map[string]store.MatchBoard{"duo-0": cheatBoard(store.BoardPlayer{ID: "76561198000000999", Name: "Fulano", Team: 3, AimFlag: true, AimRead: true})}
	snap.OppAim = map[string]store.OppAim{"76561198000000999": {Aim: cheatPtr(98.2), At: now}}
	if got, want := stats.Build(snap, now).Matches["duo-0"].AutoText(), "Aim 98 de Fulano (nota do perfil no Leetify)"; got != want {
		t.Errorf("AutoText = %q, queria %q", got, want)
	}
	snap.OppAim["76561198000000999"] = store.OppAim{Aim: cheatPtr(98.2), At: now.Add(-store.MaxAge - time.Minute)}
	snap.Expire(now)
	if len(snap.OppAim) != 0 {
		t.Fatal("a nota de Aim tinha que vencer com o cache")
	}
	mi := stats.Build(snap, now).Matches["duo-0"]
	if got, want := mi.AutoText(), "Aim ≥ 97 de Fulano (nota do perfil no Leetify)"; got != want || !mi.Out() {
		t.Errorf("depois de vencer: AutoText = %q, queria %q (fora da conta: %v)", got, want, mi.Out())
	}
}

// Regra: a liberação da matilha (Mark.Cleared) devolve a partida à conta, e a detecção não a tira mais.
func TestAutoCheaterClearedByPack(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	snap := fake.New(now).Snapshot(now)
	snap.Boards = map[string]store.MatchBoard{"duo-0": cheatBoard(store.BoardPlayer{ID: "76561198000000999", Name: "Fulano", Team: 3, Rounds: 20, Preaim: cheatPtr(2)})}
	snap.Cheaters = map[string]store.Mark{"duo-0": {By: "Alfa", At: now, Cleared: true}}
	v := stats.Build(snap, now)
	mi := v.Matches["duo-0"]
	if mi.Out() || mi.Marked || len(mi.Auto) != 0 || mi.ClearedBy != "Alfa" {
		t.Fatalf("partida liberada: %+v", mi)
	}
	if alfa := v.ByID[fake.ID(1)]; !hasMatch(alfa.Matches, "duo-0") || len(alfa.Excluded) != 0 {
		t.Fatal("a partida liberada tinha que voltar para a conta")
	}
}
