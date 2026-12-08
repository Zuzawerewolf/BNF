package stats

import (
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/pros"
	"github.com/Zuzawerewolf/BNF/internal/store"
)


func profileWith(aim, pos float64) *leetify.Profile {
	return &leetify.Profile{PrivacyMode: "public", Rating: leetify.Rating{Aim: f64(aim), Positioning: f64(pos), Utility: f64(50), Clutch: f64(0.1), Opening: f64(0.05)}}
}

// matches gera 10 partidas com tiros e headshots para dar o estilo.
func matches(shotsPerKill, hsPct int) []store.PlayerMatch {
	var out []store.PlayerMatch
	for range 10 {
		out = append(out, store.PlayerMatch{Kills: 20, Deaths: 15, Rounds: 24, Damage: 2000, Shots: 20 * shotsPerKill, HSKills: 20 * hsPct / 100})
	}
	return out
}

func TestProsMatchByStyle(t *testing.T) {
	now := time.Now()
	s := &store.Snapshot{
		ProList: []pros.Pro{{Nick: "awper", Steam: "p1", Team: "FURIA", Rank: 1}, {Nick: "rifler", Steam: "p2", Team: "MIBR", Rank: 18}, {Nick: "rifler2", Steam: "p3", Team: "MIBR", Rank: 18}},
		Pros: map[string]*store.Entry{
			"p1": {Status: leetify.StatusOK, Profile: profileWith(70, 70), Matches: matches(3, 25), FetchedAt: now},
			"p2": {Status: leetify.StatusOK, Profile: profileWith(80, 60), Matches: matches(9, 55), FetchedAt: now},
			"p3": {Status: leetify.StatusOK, Profile: profileWith(60, 50), Matches: matches(10, 50), FetchedAt: now},
		},
	}
	sniper := &Player{ID: "m1", Name: "Sniper", Status: leetify.StatusOK, Profile: profileWith(50, 55), Matches: matches(3, 22)}
	rifle := &Player{ID: "m2", Name: "Rifle", Status: leetify.StatusOK, Profile: profileWith(62, 52), Matches: matches(10, 48)}
	v := &View{Players: []*Player{sniper, rifle}, ByID: map[string]*Player{"m1": sniper, "m2": rifle}}
	got := buildPros(v, s, now)
	if len(got) != 3 || !got[0].AWP || got[1].AWP {
		t.Fatalf("pros: %+v", got)
	}
	if sniper.LikePro == nil || sniper.LikePro.Pro.Nick != "awper" || !sniper.AWPStyle {
		t.Fatalf("o AWP da matilha tinha que cair no AWP pro: %+v", sniper.LikePro)
	}
	if rifle.LikePro == nil || rifle.LikePro.Pro.Nick != "rifler2" || rifle.AWPStyle {
		t.Fatalf("o rifle da matilha tinha que cair no rifle mais parecido: %+v", rifle.LikePro)
	}
}
