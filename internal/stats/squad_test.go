package stats

import (
	"fmt"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
)

func rm(id string, at time.Time, source string, rank float64) leetify.RecentMatch {
	return leetify.RecentMatch{ID: id, FinishedAt: at.UTC().Format(time.RFC3339), DataSource: source, Rank: fp(rank)}
}

// jogador com Premier depois de cada partida; a lista pode vir em qualquer ordem.
func premierPlayer(id string, ms ...leetify.RecentMatch) *Player {
	pr := &leetify.Profile{RecentMatches: ms}
	return &Player{ID: id, Profile: pr, PremierGains: PremierGains(pr)}
}

func TestPremierGains(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	comp := rm("comp", t0.Add(-90*time.Minute), "matchmaking", 9) // Competitivo (rank_type 6): não é Premier
	six := 6
	comp.RankType = &six
	eleven := 11
	m2 := rm("m2", t0.Add(-1*time.Hour), "matchmaking", 15300)
	m2.RankType = &eleven
	p := &leetify.Profile{RecentMatches: []leetify.RecentMatch{
		rm("m3", t0, "matchmaking", 15250), // mais nova primeiro, como a API entrega
		m2,
		comp,
		rm("wing", t0.Add(-100*time.Minute), "matchmaking_wingman", 7),
		rm("zero", t0.Add(-110*time.Minute), "matchmaking", 0), // colocação sem rank
		rm("m1", t0.Add(-2*time.Hour), "matchmaking", 15000),
	}}
	g := PremierGains(p)
	if len(g) != 2 || g["m2"] != 300 || g["m3"] != -50 {
		t.Fatalf("ganhos: %v", g)
	}
	if _, has := g["m1"]; has {
		t.Fatal("a primeira partida não tem anterior para comparar")
	}
	if len(PremierGains(nil)) != 0 {
		t.Fatal("sem perfil, sem ganho")
	}
}

func TestSquadMatches(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return t0.Add(-time.Duration(h) * time.Hour) }
	// Cada um: partida base (sem ganho) e depois as partidas do grupo.
	mk := func(id string, base float64, ranks map[string]float64) *Player {
		ms := []leetify.RecentMatch{rm("base-"+id, at(50), "matchmaking", base)}
		h := 40
		for _, mid := range []string{"A", "B", "C", "D"} {
			if r, has := ranks[mid]; has {
				ms = append(ms, rm(mid, at(h), "matchmaking", r))
			}
			h -= 10
		}
		return premierPlayer(id, ms...)
	}
	// A: +100 +60 +20 (média 60). B: +300 +300 só com 2 membros com dado (um não tem anterior).
	// C: 3 membros mas só 2 com ganho. D: Wingman. O mesmo A também vem com placar de outro ângulo no feed.
	pa := mk("a", 1000, map[string]float64{"A": 1100, "B": 1400})
	pb := mk("b", 2000, map[string]float64{"A": 2060, "B": 2300})
	pc := mk("c", 3000, map[string]float64{"A": 3020})
	pd := premierPlayer("d", rm("C", at(20), "matchmaking", 5000)) // só tem a partida C: sem anterior
	pe := premierPlayer("e", rm("e0", at(60), "matchmaking", 4000), rm("C", at(20), "matchmaking", 4100))
	players := []*Player{pa, pb, pc, pd, pe}
	fpl := func(ids ...string) []FeedPlayer {
		var out []FeedPlayer
		for _, id := range ids {
			out = append(out, FeedPlayer{ID: id})
		}
		return out
	}
	feed := []FeedItem{
		{MatchID: "A", At: at(40), Map: "de_mirage", DataSource: "matchmaking", Outcome: "win", MyScore: 13, TheirScore: 7, Players: fpl("a", "b", "c")},
		{MatchID: "A", At: at(40), Map: "de_mirage", DataSource: "matchmaking", Outcome: "win", MyScore: 13, TheirScore: 7, Players: fpl("a")},
		{MatchID: "B", At: at(30), Map: "de_inferno", DataSource: "matchmaking", Outcome: "win", MyScore: 13, TheirScore: 2, Players: fpl("a", "b")}, // só 2 membros
		{MatchID: "C", At: at(20), Map: "de_nuke", DataSource: "matchmaking", Outcome: "loss", MyScore: 5, TheirScore: 13, Players: fpl("c", "d", "e")},
		{MatchID: "D", At: at(10), Map: "de_dust2", DataSource: "matchmaking_wingman", Outcome: "win", MyScore: 8, TheirScore: 4, Players: fpl("a", "b", "c")},
	}
	got := SquadMatches(feed, players, 3)
	// A: ganhos de a (+100), b (+60), c (+20) = média 60. C: nenhum tem anterior com dado completo (d sem anterior); e tem +100 só.
	if len(got) != 1 {
		t.Fatalf("só a partida A cumpre as regras: %+v", got)
	}
	g := got[0]
	if g.MatchID != "A" || fmt.Sprintf("%.1f", g.Gain) != "60.0" || len(g.Members) != 3 || g.Members[0] != "a" || g.Members[2] != "c" {
		t.Fatalf("partida A: %+v", g)
	}
	if g.Map != "de_mirage" || g.MyScore != 13 || g.TheirScore != 7 || g.Outcome != "win" || !g.At.Equal(at(40)) {
		t.Fatalf("faltou mapa, placar ou data: %+v", g)
	}
	if SquadMatches(feed, players, 0) != nil {
		t.Fatal("n zero não devolve nada")
	}
}

func TestSquadMatchesOrderAndTies(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return t0.Add(-time.Duration(h) * time.Hour) }
	var players []*Player
	for _, id := range []string{"a", "b", "c"} {
		players = append(players, premierPlayer(id,
			rm("p0", at(40), "matchmaking", 1000),
			rm("lose", at(30), "matchmaking", 900),  // -100
			rm("win1", at(20), "matchmaking", 1200), // +300
			rm("win2", at(10), "matchmaking", 1500), // +300, mais nova
		))
	}
	var feed []FeedItem
	for _, id := range []string{"lose", "win1", "win2"} {
		h := map[string]int{"lose": 30, "win1": 20, "win2": 10}[id]
		feed = append(feed, FeedItem{MatchID: id, At: at(h), DataSource: "matchmaking", Players: []FeedPlayer{{ID: "a"}, {ID: "b"}, {ID: "c"}}})
	}
	got := SquadMatches(feed, players, 2)
	if len(got) != 2 || got[0].MatchID != "win2" || got[1].MatchID != "win1" {
		t.Fatalf("empate fica com a mais nova, e a pior some do corte: %+v", got)
	}
	all := SquadMatches(feed, players, 10)
	if len(all) != 3 || all[2].MatchID != "lose" || all[2].Gain != -100 {
		t.Fatalf("ganho negativo entra na ordem: %+v", all)
	}
}

// Regra: partida em que algum membro ganhou mais que SquadMaxGain pontos de Premier não conta para
// o pódio de melhores partidas, nem com a média alta; exatamente SquadMaxGain ainda conta.
func TestSquadMatchesSkipsHugeGain(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return t0.Add(-time.Duration(h) * time.Hour) }
	// Em "salto" o x volta de um tempo parado e ganha 1001; em "teto" o y ganha exatamente 1000.
	px := premierPlayer("x", rm("x0", at(50), "matchmaking", 10000), rm("salto", at(30), "matchmaking", 11001), rm("teto", at(20), "matchmaking", 11101))
	py := premierPlayer("y", rm("y0", at(50), "matchmaking", 20000), rm("salto", at(30), "matchmaking", 20100), rm("teto", at(20), "matchmaking", 21100))
	pz := premierPlayer("z", rm("z0", at(50), "matchmaking", 30000), rm("salto", at(30), "matchmaking", 30100), rm("teto", at(20), "matchmaking", 30200))
	feed := []FeedItem{
		{MatchID: "salto", At: at(30), DataSource: "matchmaking", Players: []FeedPlayer{{ID: "x"}, {ID: "y"}, {ID: "z"}}},
		{MatchID: "teto", At: at(20), DataSource: "matchmaking", Players: []FeedPlayer{{ID: "x"}, {ID: "y"}, {ID: "z"}}},
	}
	got := SquadMatches(feed, []*Player{px, py, pz}, 3)
	if len(got) != 1 || got[0].MatchID != "teto" {
		t.Fatalf("só a partida \"teto\" (ganho de exatamente %v) entra; a com +1001 fica de fora: %+v", SquadMaxGain, got)
	}
}
