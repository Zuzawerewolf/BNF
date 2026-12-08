package bot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/mix"
)

func TestMonthlyOnlyOnDayOneWhenOn(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	day1 := time.Date(2027, 1, 1, 12, 30, 0, 0, time.UTC) // 9h30 em Brasília
	if _, _, ok := b.claimMonthly(day1); ok {
		t.Fatal("desligado não pode sair")
	}
	b.state.MonthlyOn = true
	if _, _, ok := b.claimMonthly(day1.Add(-4 * time.Hour)); ok {
		t.Fatal("antes das 9h não sai")
	}
	start, end, ok := b.claimMonthly(day1)
	if !ok || start.Month() != time.December || end.Month() != time.January {
		t.Fatalf("fechamento de dezembro: %v %v %v", start, end, ok)
	}
	if _, _, ok := b.claimMonthly(day1.Add(time.Hour)); ok {
		t.Fatal("saiu duas vezes no mesmo mês")
	}
	if _, _, ok := b.claimMonthly(time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)); ok {
		t.Fatal("dia 2 não sai")
	}
}

func TestMonthlyText(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	start, end := monthBounds(t0)
	got := monthlyText(b.view, start.AddDate(-1, 0, 0), end, "https://x")
	if !strings.Contains(got, "<b>Fechamento de") || !strings.Contains(got, "Top 3 da Nota do Grupo") || !strings.Contains(got, "1. <b>") {
		t.Fatalf("fechamento: %s", got)
	}
}

func TestMixReminderOnceBeforeAndAtTime(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.Mixes = ms
	now := time.Now().UTC()
	m := mix.New("", now)
	m.Chat, m.Msg, m.At = -100, 10, now.Add(10*time.Minute)
	m.Join(mix.Player{Name: "Zuza", TG: 7})
	ms.Add(m)
	ctx := context.Background()
	b.remindMixes(ctx, now)
	b.remindMixes(ctx, now.Add(time.Minute))
	b.remindMixes(ctx, now.Add(11*time.Minute))
	got := ft.sentTo(-100)
	if len(got) != 2 || !strings.Contains(got[0], "Mix em 15 minutos") || !strings.Contains(got[0], "tg://user?id=7") || !strings.Contains(got[1], "Hora do mix") {
		t.Fatalf("lembretes: %q", got)
	}
}

func TestMixDraftAndBenchNotice(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	ms, _ := mix.Open(t.TempDir())
	b.Mixes = ms
	now := time.Now().UTC()
	m := mix.New("2x2", now)
	m.Chat, m.Msg = -100, 10
	for i := 1; i <= 5; i++ {
		m.Join(mix.Player{Name: fmt.Sprint("P", i), TG: int64(i), Rating: float64(100 - i)})
	}
	ms.Add(m)
	ctx := context.Background()
	msg := &Message{MessageID: 10, Chat: Chat{ID: -100, Type: "supergroup"}}
	// P2 sai: P5, que estava na reserva, entra e recebe aviso no privado.
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "1", From: &User{ID: 2}, Data: "m:" + m.ID + ":out", Message: msg}})
	if got := ft.sentTo(5); len(got) != 1 || !strings.Contains(got[0], "saiu da reserva") {
		t.Fatalf("aviso da reserva: %q", got)
	}
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "2", From: &User{ID: 1}, Data: "m:" + m.ID + ":draft", Message: msg}})
	cur, _ := ms.Get(m.ID)
	if cur.State != mix.StateDraft {
		t.Fatalf("estado: %s", cur.State)
	}
	// Capitães: P1 (time 0) e P3 (time 1); o time 1 escolhe primeiro.
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "3", From: &User{ID: 3}, Data: "m:" + m.ID + ":pk:0:0", Message: msg}})
	cur, _ = ms.Get(m.ID)
	if cur.State != mix.StateDraft || len(cur.Teams[1].Players) != 2 {
		t.Fatalf("primeira escolha: %+v", cur.Teams)
	}
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "4", From: &User{ID: 1}, Data: "m:" + m.ID + ":pk:1:0", Message: msg}})
	cur, _ = ms.Get(m.ID)
	if cur.State != mix.StateClosed {
		t.Fatalf("depois de escolher todo mundo: %s", cur.State)
	}
}
