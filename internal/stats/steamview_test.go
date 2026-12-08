package stats

import (
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/faceit"
	"github.com/Zuzawerewolf/BNF/internal/steam"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

func TestWeekHours(t *testing.T) {
	now := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	day := func(d int) string { return now.In(brt).AddDate(0, 0, -d).Format("2006-01-02") }
	days := []store.DayMinutes{{Day: day(14), Min: 1000}, {Day: day(7), Min: 1600}, {Day: day(0), Min: 2800}}
	weeks, last7 := weekHours(days, now)
	if last7 == nil || *last7 != 20 {
		t.Fatalf("últimos 7 dias: %v", last7)
	}
	if len(weeks) != 2 || weeks[0].Hours != 10 || weeks[1].Hours != 20 || weeks[1].H != 100 {
		t.Fatalf("semanas: %+v", weeks)
	}
	if w, l := weekHours(days[:1], now); w != nil || l != nil {
		t.Fatal("com um dia só não dá semana")
	}
}

func TestBannedOpps(t *testing.T) {
	now := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	played := now.Add(-5 * 24 * time.Hour)
	m := store.PlayerMatch{ID: "m1", FinishedAt: played, Map: "de_mirage", Opp: []store.Opp{{ID: "x", Name: "cheater"}, {ID: "y", Name: "velho"}}}
	v := &View{ByID: map[string]*Player{}}
	a := &Player{ID: "a", Name: "Acey", Matches: []store.PlayerMatch{m}}
	v.Players = []*Player{a}
	s := &store.Snapshot{OppBans: map[string]store.OppBan{
		"x": {Ban: steam.Ban{VAC: 1, Days: 2}, BannedAt: now.Add(-2 * 24 * time.Hour)},
		"y": {Ban: steam.Ban{VAC: 1, Days: 400}, BannedAt: now.Add(-400 * 24 * time.Hour)},
	}}
	got := buildBannedOpps(v, s)
	if len(got) != 1 || got[0].ID != "x" || got[0].With[0] != "Acey" || !got[0].Live(now) {
		t.Fatalf("banidos: %+v", got)
	}
}

func TestHLTVAndADRRanked(t *testing.T) {
	var ms []store.PlayerMatch
	for range 5 {
		ms = append(ms, store.PlayerMatch{Kills: 20, Deaths: 15, Rounds: 24, Damage: 2400, Multi1k: 8, Multi2k: 4, Multi3k: 1})
	}
	h, a := hltv1(ms)
	if h == nil || a == nil || *a != 100 || *h != *HLTV(ms) {
		t.Fatalf("hltv %v adr %v", h, a)
	}
	p := &Player{ID: "a", Name: "A", Matches: ms}
	p.HLTV1, p.ADR = hltv1(ms)
	r := BuildRankings([]*Player{p})
	for _, x := range r {
		if (x.Def.ID == "hltv1" || x.Def.ID == "adr") && len(x.Entries) != 1 {
			t.Fatalf("rank %s vazio", x.Def.ID)
		}
	}
}

func TestFaceitRankingReplacesLeetifyOne(t *testing.T) {
	now := time.Now()
	a := &Player{ID: "a", Name: "A", Faceit: &faceit.Player{ID: "x", Elo: 2000}}
	b := &Player{ID: "b", Name: "B"}
	v := &View{Players: []*Player{a, b}, Rankings: []Ranking{{Def: RankingDef{ID: "faceit"}}}}
	useFaceitAPI(v)
	r := v.Rankings[0]
	if !r.Def.Faceit || len(r.Entries) != 1 || r.Entries[0].ID != "a" {
		t.Fatalf("rank: %+v", r)
	}
	s := &store.Snapshot{Faceit: map[string]faceit.Player{"a": {ID: "x", Expires: now.Add(-time.Minute)}, "b": {ID: "y", Expires: now.Add(time.Minute)}}}
	s.Expire(now)
	if _, ok := s.Faceit["a"]; ok || len(s.Faceit) != 1 {
		t.Fatal("dado vencido da FACEIT tem que sair do cache")
	}
}
