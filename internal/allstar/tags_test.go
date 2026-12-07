package allstar

import (
	"strings"
	"testing"
)

func TestTagsFromTitle(t *testing.T) {
	got := strings.Fields(JoinTags("Anubis AK-47 1V2 4K Clutch", nil))
	for _, want := range []string{"4k", "clutch"} {
		if !HasTag(got, want) {
			t.Fatalf("%q sem %s", got, want)
		}
	}
	if HasTag(strings.Fields(JoinTags("space", nil)), "ace") {
		t.Fatal("space não é ace")
	}
	if !HasTag(strings.Fields(JoinTags("Ace na Mirage", nil)), "ace") {
		t.Fatal("ace no começo")
	}
	if !HasTag(strings.Fields(JoinTags("algo", []string{"teamkill"})), "teamkill") {
		t.Fatal("marca gravada some")
	}
}

func TestWithMemesKeepsTwoExtraPerPerson(t *testing.T) {
	best := []Clip{{ID: "a", URL: "https://media2.allstar.gg/a.mp4", SteamID: "1"}}
	extra := []Clip{
		{ID: "a", URL: "https://media2.allstar.gg/a.mp4", SteamID: "1"},
		{ID: "b", URL: "https://media2.allstar.gg/b.mp4", SteamID: "1", Tags: []string{"teamkill"}},
		{ID: "c", URL: "https://media2.allstar.gg/c.mp4", SteamID: "1", Tags: []string{"knife"}},
		{ID: "d", URL: "https://media2.allstar.gg/d.mp4", SteamID: "1", Tags: []string{"flash"}},
	}
	got := WithMemes(best, extra)
	if len(got) != 3 || got[1].ID != "b" || got[2].ID != "c" {
		t.Fatalf("extras: %+v", got)
	}
}
