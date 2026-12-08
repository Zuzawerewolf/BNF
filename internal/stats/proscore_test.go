package stats

import (
	"math"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
)

func f64(v float64) *float64 { return &v }

func TestScoreMatchUsesMapStatsOnly(t *testing.T) {
	m := &leetify.Match{
		ID: "maj-1", MapName: "de_mirage", DataSource: "faceit",
		Stats: []leetify.MatchPlayerStats{
			{
				Steam64ID: "76561198000000001", Name: "Pro",
				InitialTeamNumber: 1, TotalKills: 24, TotalDeaths: 12, RoundsCount: 24,
				Multi1k: 10, Multi2k: 5, Multi3k: 1,
				LeetifyRating: f64(2),
				AccuracyHead:  f64(0.25), ReactionTime: f64(0.5), Preaim: f64(8),
				SprayAccuracy: f64(0.4), CounterStrafingShotsGoodRatio: f64(0.9),
				TradeKillOpportunities: 10, TradeKillsSucceed: 6,
				FlashbangThrown: 8, FlashbangHitFriend: 1, FlashbangLeadingToKill: 3,
			},
		},
	}
	notes := ScoreMatch(m)
	if len(notes) != 1 || notes[0].Score == nil || notes[0].Score.Value == nil {
		t.Fatalf("partida sem nota: %+v", notes)
	}
	if notes[0].Score.Penalty != 0 || notes[0].Score.Volume != 0 {
		t.Fatalf("conta da partida não leva punição de Premier nem volume: %+v", notes[0].Score)
	}
	got := map[string]*float64{}
	for _, c := range notes[0].Score.Components {
		got[c.ID] = c.Raw
	}
	for _, id := range []string{"premier", "premier_peak", "aim", "utility", "positioning", "streak", "winrate", "flash_kill"} {
		if got[id] != nil {
			t.Errorf("%s entrou sem a API mandar o número do perfil: %v", id, *got[id])
		}
	}
	for _, id := range []string{"hltv", "leetify", "multikills", "hs", "reaction", "preaim", "spray", "strafe", "trades", "flash_friend"} {
		if got[id] == nil {
			t.Errorf("%s tinha dado na partida e ficou de fora", id)
		}
	}
	if math.Abs(*got["leetify"]-2) > 1e-9 {
		t.Errorf("leetify da partida: %v", *got["leetify"])
	}
	if math.Abs(*got["hs"]-25) > 1e-9 {
		t.Errorf("head accuracy da partida devia ir para a escala 0–100 do perfil: %v", *got["hs"])
	}
	if math.Abs(*got["reaction"]-500) > 1e-6 {
		t.Errorf("reação da partida vem em segundos: %v", *got["reaction"])
	}
	if *notes[0].Score.Value < MinScore || *notes[0].Score.Value > MaxScore {
		t.Errorf("nota fora da trava: %v", *notes[0].Score.Value)
	}
}

func TestScoreProfileSkipsMatchTotals(t *testing.T) {
	p := &leetify.Profile{
		PrivacyMode: "public", Steam64ID: "76561198000000002", Name: "Pro",
		TotalMatches: 400, Winrate: f64(0.55),
		Ranks:  leetify.Ranks{Premier: f64(20000), Leetify: f64(1.2)},
		Rating: leetify.Rating{Aim: f64(70), Utility: f64(60), Positioning: f64(55)},
		Stats:  leetify.Stats{AccuracyHead: f64(20), ReactionTimeMs: f64(550)},
		RecentMatches: []leetify.RecentMatch{
			{Outcome: "win", FinishedAt: "2026-12-07T00:00:00Z"},
			{Outcome: "win", FinishedAt: "2026-12-06T00:00:00Z"},
		},
	}
	s := ScoreProfile(p, time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	if s == nil || s.Value == nil {
		t.Fatal("perfil público sem nota")
	}
	if s.Penalty != 0 {
		t.Errorf("com Premier não há punição: %v", s.Penalty)
	}
	if s.Volume <= 0 {
		t.Error("perfil com partidas devia ganhar bônus de volume")
	}
	raw := map[string]*float64{}
	for _, c := range s.Components {
		raw[c.ID] = c.Raw
	}
	if raw["aim"] == nil || raw["premier"] == nil || raw["streak"] == nil {
		t.Fatalf("perfil não entrou na fórmula: aim=%v premier=%v streak=%v", raw["aim"], raw["premier"], raw["streak"])
	}
	if raw["hltv"] != nil || raw["multikills"] != nil {
		t.Fatal("HLTV e multikills não vêm do perfil")
	}
	if *raw["streak"] != 2 {
		t.Errorf("sequência do perfil: %v", *raw["streak"])
	}
}

func TestScoreProfilePrivateIsNil(t *testing.T) {
	if ScoreProfile(&leetify.Profile{PrivacyMode: "private", Name: "X"}, time.Now()) != nil {
		t.Fatal("perfil fechado não tem nota")
	}
	if ScoreMatch(nil) != nil {
		t.Fatal("partida vazia")
	}
}
