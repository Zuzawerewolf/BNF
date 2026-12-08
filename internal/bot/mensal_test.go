package bot

import (
	"strings"
	"testing"
	"time"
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
