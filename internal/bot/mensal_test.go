package bot

import (
	"context"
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
