package bot

import (
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func TestPlayerTextFallsBackToSteam(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	v := stats.Build(fake.New(now).Snapshot(now), now)
	var off *stats.Player
	for _, p := range v.Players {
		if !p.Available() {
			off = p
		}
	}
	if off == nil {
		off = v.Players[0]
		off.Profile, off.Status = nil, leetify.StatusNotFound
	}
	got := playerText(v, off, "https://x")
	if !strings.Contains(got, "Carreira: K/D") || !strings.Contains(got, "Pela Steam") {
		t.Fatalf("ficha sem Steam: %s", got)
	}
	if r := v.Ranking("horas2w"); r == nil || len(r.Entries) != len(v.Players) {
		t.Fatal("rank de horas tinha que ter a matilha toda")
	}
}
