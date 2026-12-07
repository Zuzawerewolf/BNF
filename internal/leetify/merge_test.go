package leetify

import "testing"

func f(v float64) *float64 { return &v }

func TestMergeProfilesMedianAndFill(t *testing.T) {
	a := &Profile{
		PrivacyMode: "public", Name: "A", TotalMatches: 10, Winrate: f(0.4),
		Ranks:           Ranks{Leetify: f(1), Competitive: []MapRank{{MapName: "de_mirage", Rank: 10}}},
		Rating:          Rating{Aim: f(80)},
		RecentTeammates: []Teammate{{Steam64ID: "76561198000000001", RecentMatchesCount: 4}},
		RecentMatches:   []RecentMatch{{ID: "m1", FinishedAt: "2026-12-01T00:00:00Z", LeetifyRating: f(1), Score: []float64{13, 7}}},
	}
	b := &Profile{
		PrivacyMode: "public", Name: "B", TotalMatches: 30, Winrate: f(0.6),
		Ranks:           Ranks{Leetify: f(3), Premier: f(20000), Competitive: []MapRank{{MapName: "de_inferno", Rank: 8}, {MapName: "de_mirage", Rank: 14}}},
		RecentTeammates: []Teammate{{Steam64ID: "76561198000000001", RecentMatchesCount: 8}, {Steam64ID: "76561198000000002", RecentMatchesCount: 3}},
		RecentMatches:   []RecentMatch{{ID: "m2", FinishedAt: "2026-12-02T00:00:00Z", Score: []float64{9, 13}}, {ID: "m1", FinishedAt: "2026-12-01T00:00:00Z", LeetifyRating: f(3), Score: []float64{13, 11}}},
	}
	got := MergeProfiles(a, b)
	if *got.Ranks.Leetify != 2 || *got.Winrate != 0.5 || got.TotalMatches != 20 {
		t.Fatalf("mediana: leetify %v winrate %v partidas %v", *got.Ranks.Leetify, *got.Winrate, got.TotalMatches)
	}
	if got.Ranks.Premier == nil || *got.Ranks.Premier != 20000 || got.Rating.Aim == nil || *got.Rating.Aim != 80 {
		t.Fatal("campo que só uma chave mandou tem que permanecer")
	}
	if got.Name != "A" {
		t.Fatalf("nome fica o da primeira leitura quando os dois existem: %s", got.Name)
	}
	if len(got.RecentTeammates) != 2 || got.RecentTeammates[0].RecentMatchesCount != 6 {
		t.Fatalf("companheiros: %+v", got.RecentTeammates)
	}
	if len(got.RecentMatches) != 2 || got.RecentMatches[0].ID != "m2" || *got.RecentMatches[1].LeetifyRating != 2 {
		t.Fatalf("partidas recentes: %+v", got.RecentMatches)
	}
	if len(got.Ranks.Competitive) != 2 {
		t.Fatalf("mapas: %+v", got.Ranks.Competitive)
	}
	for _, m := range got.Ranks.Competitive {
		if m.MapName == "de_mirage" && m.Rank != 12 {
			t.Fatalf("patente de mirage na mediana: %v", m.Rank)
		}
	}
}

func TestMergeIgnoresPrivate(t *testing.T) {
	pub := &Profile{PrivacyMode: "public", Ranks: Ranks{Leetify: f(2)}}
	priv := &Profile{PrivacyMode: "private", Ranks: Ranks{Leetify: f(0)}}
	got := MergeProfiles(pub, priv)
	if got.PrivacyMode != "public" || *got.Ranks.Leetify != 2 {
		t.Fatalf("perfil fechado não pode puxar o número: %+v", got.Ranks.Leetify)
	}
}

func TestMergeMatchesUnion(t *testing.T) {
	id := "76561198000000001"
	a := []Match{{ID: "1", FinishedAt: "2026-12-01T00:00:00Z", MapName: "de_mirage", Stats: []MatchPlayerStats{{Steam64ID: id, TotalKills: 10, InitialTeamNumber: 2}}}}
	b := []Match{
		{ID: "1", FinishedAt: "2026-12-01T00:00:00Z", HasBannedPlayer: true, Stats: []MatchPlayerStats{{Steam64ID: id, TotalKills: 14, InitialTeamNumber: 3}}},
		{ID: "2", FinishedAt: "2026-12-03T00:00:00Z", MapName: "de_nuke", Stats: []MatchPlayerStats{{Steam64ID: id, TotalKills: 5}}},
	}
	got := MergeMatches(a, b)
	if len(got) != 2 || got[0].ID != "2" {
		t.Fatalf("união e ordem: %+v", got)
	}
	row := got[1].Stats[0]
	if row.TotalKills != 12 || row.InitialTeamNumber != 2 || !got[1].HasBannedPlayer || got[1].MapName != "de_mirage" {
		t.Fatalf("linha da partida: %+v banned %v", row, got[1].HasBannedPlayer)
	}
}

func TestMergeBansUnion(t *testing.T) {
	x := Ban{Platform: "faceit", PlatformNickname: "fulano", BannedSince: "2025-01-02T03:04:05Z"}
	y := Ban{Platform: "esea", PlatformNickname: "fulano", BannedSince: "2025-02-02T03:04:05Z"}
	a := &Profile{PrivacyMode: "public", Bans: []Ban{x}}
	b := &Profile{PrivacyMode: "public", Bans: []Ban{x, y}}
	got := MergeProfiles(a, b)
	if len(got.Bans) != 2 || got.Bans[0] != x || got.Bans[1] != y {
		t.Fatalf("bans: %+v", got.Bans)
	}
}
