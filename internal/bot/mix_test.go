package bot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

func TestMixFlowInGroup(t *testing.T) {
	ft := &fakeTelegram{members: map[int64]string{}}
	b, _, _ := subBot(t, ft)
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.Mixes = ms
	changed := 0
	b.OnMix = func() { changed++ }
	ctx := context.Background()
	group := Chat{ID: -100, Type: "supergroup"}

	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: group, From: &User{ID: 1, FirstName: "Zuza"}, Text: "/mix hoje 22h mirage"}})
	cur, ok := ms.Active(-100, time.Now().UTC())
	if !ok || cur.Map != "de_mirage" || len(cur.Players) != 1 || cur.Msg == 0 {
		t.Fatalf("mix criado: %+v %v", cur, ok)
	}
	card := ft.sentTo(-100)
	if len(card) != 1 || !strings.Contains(card[0], "Mirage") || !strings.Contains(card[0], "Faltam 9") {
		t.Fatalf("cartão: %q", card)
	}

	msg := &Message{MessageID: cur.Msg, Chat: group}
	for i := 2; i <= 11; i++ {
		b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: fmt.Sprint(i), From: &User{ID: int64(i), FirstName: fmt.Sprintf("P%d", i)}, Data: "m:" + cur.ID + ":in", Message: msg}})
	}
	b.handle(ctx, Update{Message: &Message{MessageID: 2, Chat: group, From: &User{ID: 1}, Text: "/mix add Visitante"}})
	cur, _ = ms.Get(cur.ID)
	if len(cur.Players) != 12 || cur.Players[11].Name != "Visitante" || !cur.Players[11].Guest() {
		t.Fatalf("lista: %+v", cur.Players)
	}

	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "go", From: &User{ID: 5}, Data: "m:" + cur.ID + ":go", Message: &Message{MessageID: cur.Msg, Chat: group}}})
	cur, _ = ms.Get(cur.ID)
	if cur.State != mix.StateClosed || len(cur.Teams) != 2 || len(cur.Bench) != 2 {
		t.Fatalf("sorteio: %s times %d reserva %d", cur.State, len(cur.Teams), len(cur.Bench))
	}
	last := ft.edits[len(ft.edits)-1]["text"].(string)
	if !strings.Contains(last, "Azul") || !strings.Contains(last, "Reserva") {
		t.Fatalf("cartão sorteado: %s", last)
	}

	b.handle(ctx, Update{Message: &Message{MessageID: 3, Chat: group, From: &User{ID: 9}, Text: "/placar 9 13"}})
	cur, _ = ms.Get(cur.ID)
	if cur.State != mix.StateDone || cur.Champion() != 1 || cur.Games[0].ScoreB != 13 {
		t.Fatalf("placar: %+v", cur.Games)
	}
	if changed == 0 {
		t.Fatal("o site não foi avisado")
	}

	// Clipe mandado por quem jogou entra no mix.
	if got := b.clipMix(&User{ID: 3}); got != cur.ID {
		t.Fatalf("clipe de quem jogou: %q", got)
	}
}

func TestMixScoreFromLeetify(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	ms, _ := mix.Open(t.TempDir())
	b.Mixes = ms
	v := b.view
	now := time.Now().UTC()
	m := mix.New("", now.Add(-2*time.Hour))
	m.Chat, m.Msg = -100, 55
	for i := 1; i <= 4; i++ {
		m.Join(mix.Player{Name: fmt.Sprint(i), Steam: fake.ID(i), Rating: float64(i)})
	}
	m.Draw(nil, now.Add(-2*time.Hour))
	ms.Add(m)
	a, bb := v.ByID[m.Teams[0].Players[0].Steam], v.ByID[m.Teams[1].Players[0].Steam]
	at := now.Add(-time.Hour)
	a.Matches = append([]store.PlayerMatch{{ID: "mm", FinishedAt: at, Outcome: "win", MyScore: 13, TheirScore: 4}}, a.Matches...)
	bb.Matches = append([]store.PlayerMatch{{ID: "mm", FinishedAt: at, Outcome: "loss", MyScore: 4, TheirScore: 13}}, bb.Matches...)

	b.checkMixes(context.Background(), v, now)
	got, _ := ms.Get(m.ID)
	if got.State != mix.StateDone || got.Champion() != 0 || !got.Games[0].Auto || got.Games[0].ScoreA != 13 {
		t.Fatalf("placar automático: %+v", got.Games)
	}
	if s := ft.sentTo(-100); len(s) != 1 || !strings.Contains(s[0], "Leetify") {
		t.Fatalf("aviso: %q", s)
	}
}
