package stats_test

import (
	"slices"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// squadSnap tem quatro partidas de Premier com Alfa, Bravo e Delta no mesmo time, Charlie do
// outro lado, e Delta fora do ranking. Cada um ganha +100, +200 e +50 depois da partida base.
func squadSnap(now time.Time) *store.Snapshot {
	w := fake.New(now)
	w.Players[fake.ID(4)].Friend.ForaDoRanking = true
	team := []int{1, 2, 4}
	ranks := map[string]float64{"sq-0": 10000, "sq-1": 10100, "sq-2": 10300, "sq-3": 10350}
	for i, id := range []string{"sq-0", "sq-1", "sq-2", "sq-3"} {
		w.AddGame(now, fake.Game{ID: id, Map: "de_mirage", Source: "matchmaking", Ago: time.Duration(200-50*i) * time.Hour,
			Mine: 13, Them: 7, Team: team, Enemy: []int{3}, Kills: map[int]int{1: 20, 2: 18, 3: 9, 4: 15}})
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
	return snap
}

// Regra: a partida entra com 3 da matilha com ganho de Premier, contando quem está fora do
// ranking; a média é sobre os três. O cartão mostra o time inteiro da partida completa (os 5),
// sem ninguém do time adversário; sem a partida completa, fica com os membros que jogaram.
func TestSquadComForaDoRankingETimeInteiro(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	snap := squadSnap(now)
	snap.Boards = map[string]store.MatchBoard{"sq-2": {ID: "sq-2", Players: []store.BoardPlayer{
		{ID: fake.ID(1), Name: "a", Team: 2, Kills: 20},
		{ID: fake.ID(2), Name: "b", Team: 2, Kills: 18},
		{ID: fake.ID(4), Name: "d", Team: 2, Kills: 15},
		{ID: "76561198000000901", Name: "Visitante Um", Team: 2, Kills: 11},
		{ID: "76561198000000902", Name: "Visitante Dois", Team: 2, Kills: 14},
		{ID: fake.ID(3), Name: "c", Team: 3, Kills: 9},
		{ID: "76561198000000903", Name: "Rival Um", Team: 3, Kills: 30},
		{ID: "76561198000000904", Name: "Rival Dois", Team: 3},
		{ID: "76561198000000905", Name: "Rival Três", Team: 3},
		{ID: "76561198000000906", Name: "Rival Quatro", Team: 3},
	}}}
	v := stats.Build(snap, now)
	if !v.ByID[fake.ID(4)].Unranked {
		t.Fatal("Delta devia estar fora do ranking")
	}
	got := v.SquadMatches(5)
	if len(got) != 3 {
		t.Fatalf("com Delta fora do ranking contando, entram sq-1, sq-2 e sq-3: %+v", got)
	}
	byID := map[string]stats.SquadMatch{}
	for _, m := range got {
		byID[m.MatchID] = m
		if len(m.Members) != 3 || !slices.Contains(m.Members, fake.ID(4)) {
			t.Errorf("%s: os três membros, Delta incluído: %v", m.MatchID, m.Members)
		}
	}
	if g := byID["sq-2"].Gain; g != 200 {
		t.Errorf("média da sq-2 = %v, queria +200 (os três ganharam 200)", g)
	}

	team := byID["sq-2"].Team
	if len(team) != 5 {
		t.Fatalf("o cartão tem os 5 do time: %+v", team)
	}
	want := []string{fake.ID(1), fake.ID(2), fake.ID(4), "76561198000000902", "76561198000000901"}
	for i, s := range team {
		if s.ID != want[i] {
			t.Fatalf("ordem do time: membros pelo ganho, depois os de fora por kills; veio %+v", team)
		}
		if s.ID == fake.ID(3) || s.Name == "Rival Um" {
			t.Fatalf("time adversário no cartão: %+v", s)
		}
	}
	if d := team[2]; d.P == nil || d.Ranked || !d.HasGain || d.Gain != 200 || d.Name != v.ByID[fake.ID(4)].Name {
		t.Errorf("Delta: membro fora do ranking, sem link e com ganho: %+v", d)
	}
	if a := team[0]; !a.Ranked || a.P == nil || !a.HasGain {
		t.Errorf("Alfa: membro no ranking com ganho: %+v", a)
	}
	if o := team[3]; o.P != nil || o.Ranked || o.HasGain || o.Name != "Visitante Dois" {
		t.Errorf("de fora: sem perfil, sem link e sem ganho: %+v", o)
	}

	// Sem partida completa: só os membros que jogaram, do time da matilha.
	noBoard := byID["sq-1"].Team
	if len(noBoard) != 3 {
		t.Fatalf("sem board, os membros conhecidos: %+v", noBoard)
	}
	for _, s := range noBoard {
		if s.P == nil || !slices.Contains([]string{fake.ID(1), fake.ID(2), fake.ID(4)}, s.ID) {
			t.Errorf("sem board entrou quem não devia: %+v", s)
		}
	}

	// O pódio não traz quem está fora do ranking de volta para o feed nem para as duplas.
	for _, it := range v.Feed {
		for _, fp := range it.Players {
			if fp.ID == fake.ID(4) {
				t.Fatal("Delta voltou para o feed")
			}
		}
	}
}
