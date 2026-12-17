package bot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/facts"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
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

func TestMixCallOncePerDayAndBanOnce(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	b.state.Ready = true
	// Meio-dia em Brasília: o chamado é um por dia de Brasília, e com o relógio de verdade a
	// segunda passada (um minuto depois) às 23:59 caía no dia seguinte e chamava de novo.
	today := time.Now().In(brt)
	now := time.Date(today.Year(), today.Month(), today.Day(), 12, 0, 0, 0, brt).UTC()
	v := b.view
	if len(v.Players) < mixCallMin {
		t.Fatalf("a matilha de teste tem %d, precisa de %d", len(v.Players), mixCallMin)
	}
	// Com um a menos que o mínimo não chama.
	for _, p := range v.Players[:mixCallMin-1] {
		p.Playing = true
	}
	if chats, _ := b.claimMixCall(v, now); len(chats) != 0 {
		t.Fatalf("chamou mix com %d jogando", mixCallMin-1)
	}
	v.Players[mixCallMin-1].Playing = true
	v.Players[0].Lobby = "109775241234567890"
	v.Banned = []stats.BannedOpp{{ID: "x", Name: "cheater", VAC: 1, BannedAt: now.Add(-24 * time.Hour), Match: store.PlayerMatch{Map: "de_mirage", FinishedAt: now.Add(-48 * time.Hour), Outcome: "loss", MyScore: 9, TheirScore: 13}, With: []string{v.Players[0].Name}}}
	b.OnView(context.Background(), v, now)
	b.OnView(context.Background(), v, now.Add(time.Minute))
	got := ft.sentTo(-100)
	calls, bans := 0, 0
	for _, m := range got {
		if strings.Contains(m, "Bora um mix") {
			calls++
		}
		if strings.Contains(m, "levou VAC") {
			bans++
		}
	}
	if calls != 1 || bans != 1 {
		t.Fatalf("chamado %d, ban %d: %q", calls, bans, got)
	}
	ft.mu.Lock()
	var kb string
	for _, m := range ft.sent {
		if strings.Contains(fmt.Sprint(m["text"]), "Bora um mix") {
			kb = fmt.Sprint(m["reply_markup"])
		}
	}
	ft.mu.Unlock()
	if !strings.Contains(kb, "/lobby/"+v.Players[0].ID+"?l=109775241234567890") || !strings.Contains(kb, "M:new") {
		t.Fatalf("botões do chamado: %s", kb)
	}
}

func TestFactTextIsNotForced(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	got := b.factText(b.view)
	if !strings.HasPrefix(got, "<b>Fun fact</b>\n") {
		t.Fatalf("fato: %s", got)
	}
	if b.factText(b.view) == got && len(facts.All(b.view, time.Now(), func(s string) string { return s })) > 1 {
		t.Fatal("repetiu o mesmo fato em seguida")
	}
}

func TestPartyTextLinksTheMatch(t *testing.T) {
	v := &stats.View{ByID: map[string]*stats.Player{"1": {ID: "1", Name: "Toberal"}, "2": {ID: "2", Name: "Kiwa"}}}
	got := partyText(v, stats.FeedItem{MatchID: "abc-123", Map: "de_cache", Outcome: "loss", MyScore: 11, TheirScore: 13,
		Players: []stats.FeedPlayer{{ID: "1", Kills: 20, Deaths: 15}, {ID: "2", Kills: 12, Deaths: 18}}}, "https://x", true)
	if !strings.Contains(got, "https://x/partida/abc-123") || !strings.Contains(got, "https://leetify.com/app/match-details/abc-123") || !strings.Contains(got, "Toberal 20/15 · Kiwa 12/18") || !strings.Contains(got, "O melhor do mapa") || !strings.Contains(got, "<b>Toberal</b>") {
		t.Fatalf("party: %s", got)
	}
}

func TestPartyTextVariants(t *testing.T) {
	v := &stats.View{ByID: map[string]*stats.Player{"1": {ID: "1", Name: "Toberal"}, "2": {ID: "2", Name: "Kiwa"}}}
	pl := []stats.FeedPlayer{{ID: "1", Kills: 30, Deaths: 20}, {ID: "2", Kills: 10, Deaths: 20}}
	ot := partyText(v, stats.FeedItem{MatchID: "x1", Map: "de_nuke", Outcome: "win", MyScore: 16, TheirScore: 14, Players: pl}, "https://x", true)
	if !strings.Contains(ot, "OT") && !strings.Contains(ot, "overtime") {
		t.Fatalf("vitória no OT sem falar de OT: %s", ot)
	}
	seen := map[string]bool{}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		got := partyText(v, stats.FeedItem{MatchID: id, Map: "de_nuke", Outcome: "loss", MyScore: 9, TheirScore: 13, Players: pl}, "https://x", true)
		if strings.ContainsAny(strings.Split(got, "\n")[0], "{}") {
			t.Fatalf("texto com chave sobrando: %s", got)
		}
		seen[strings.Split(got, "\n")[0]] = true
	}
	if len(seen) < 3 {
		t.Fatalf("pouca variação: %v", seen)
	}
}
