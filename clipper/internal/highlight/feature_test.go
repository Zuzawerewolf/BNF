package highlight

import "testing"

func TestFeatures(t *testing.T) {
	pack := map[string]bool{"a": true, "b": true}
	m := Match{
		Kills: []Kill{
			{Round: 1, Killer: "a", Victim: "x", Headshot: true}, {Round: 1, Killer: "a", Victim: "y"}, {Round: 1, Killer: "a", Victim: "z", Headshot: true},
			{Round: 2, Killer: "b", Victim: "x"}, {Round: 2, Killer: "x", Victim: "a"},
			{Round: 3, Killer: "b", Victim: "y"}, {Round: 3, Killer: "b", Victim: "z"},
			{Round: 4, Killer: "a", Victim: "b", Teamkill: true},
		},
		Rounds: []Round{{Num: 1, MVP: "a"}, {Num: 3, ClutchBy: "b", ClutchVs: 2, MVP: "b"}},
	}
	moments := []Moment{{Steam64: "b", Score: 90}, {Steam64: "a", Score: 70}, {Steam64: "a", Score: 80}}
	play, mvp, line := Features(m, pack, moments)
	if play != 0 {
		t.Fatalf("jogada %d", play)
	}
	// a e b com 3 kills; a morreu 1 vez e b 1 (teamkill conta morte): empate, a tem mais HS.
	if mvp != 2 || line.Steam64 != "a" {
		t.Fatalf("mvp %d %+v", mvp, line)
	}
	if got := line.String(); got != "3-1 · 67% HS · 1 round de 3K+ · 1 MVP de round" {
		t.Fatalf("linha %q", got)
	}
	if got := (PlayerLine{Kills: 20, Deaths: 10, Headshots: 10, Multi: 2, Clutches: 2, MVPs: 3}).String(); got != "20-10 · 50% HS · 2 rounds de 3K+ · 2 clutches · 3 MVPs de round" {
		t.Fatalf("plural %q", got)
	}
	if p, v, _ := Features(Match{}, pack, nil); p != -1 || v != -1 {
		t.Fatalf("vazio: %d %d", p, v)
	}
}
