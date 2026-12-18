package bot

import (
	"context"
	"testing"
	"time"
)

func TestAbaloTopicoEMadrugada(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	b.Admins = map[int64]bool{7: true}
	b.QuietFrom, b.QuietTo = 0, 8
	ctx := context.Background()
	grupo := Chat{ID: -100, Type: "supergroup", Title: "Bad News Furs"}

	// Fora de tópico, só explica. Quem não é admin é ignorado.
	b.cmdAbalo(ctx, &Message{MessageID: 1, Chat: grupo, From: &User{ID: 7}}, "")
	b.cmdAbalo(ctx, &Message{MessageID: 2, Chat: grupo, From: &User{ID: 8}, ThreadID: 55, IsTopic: true}, "")
	if b.state.Abalo != nil {
		t.Fatal("abalo ligado sem tópico ou por quem não é admin")
	}
	b.cmdAbalo(ctx, &Message{MessageID: 3, Chat: grupo, From: &User{ID: 7}, ThreadID: 55, IsTopic: true}, "")
	if a := b.state.Abalo; a == nil || a.Chat != -100 || a.Thread != 55 {
		t.Fatalf("abalo: %+v", b.state.Abalo)
	}

	// Aviso comum vai para o tópico.
	ft.mu.Lock()
	ft.sent = nil
	ft.mu.Unlock()
	fctx, feed := b.feed(ctx, []int64{-100, 42})
	for _, id := range feed {
		b.send(fctx, id, "partida", 0)
	}
	ft.mu.Lock()
	if len(ft.sent) != 2 || num(ft.sent[0]["message_thread_id"]) != 55 || ft.sent[1]["message_thread_id"] != nil {
		t.Fatalf("feed: %v", ft.sent)
	}
	ft.sent = nil
	ft.mu.Unlock()

	// De madrugada o geral guarda; de manhã manda, sem tópico.
	madrugada := time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC) // 3h em Brasília
	b.postMain(fctx, -100, Out{Text: "clip da semana"}, madrugada)
	b.flushHeld(ctx, madrugada.Add(time.Hour))
	if ft.count() != 0 || len(b.state.Held) != 1 {
		t.Fatalf("mandou de madrugada: %d enviados, %d guardados", ft.count(), len(b.state.Held))
	}
	b.flushHeld(ctx, madrugada.Add(6*time.Hour)) // 9h
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if len(ft.sent) != 1 || ft.sent[0]["text"] != "clip da semana" || ft.sent[0]["message_thread_id"] != nil {
		t.Fatalf("de manhã: %v", ft.sent)
	}
	if len(b.state.Held) != 0 {
		t.Fatal("guardado não limpou")
	}
}

func TestInsana(t *testing.T) {
	for title, want := range map[string]bool{
		"Mirage MP9 1V2 Ace Clutch": true, "Wallbang Galil AR 1V4 Clutch": true, "AK-47 4K": false,
		"2K": false, "Deagle 1v3": true, "Placement": false,
	} {
		if insana(title, 100) != want {
			t.Errorf("%q: queria %v", title, want)
		}
	}
	if !insana("AK-47 4K", 230) {
		t.Error("nota alta deveria valer")
	}
}

func num(v any) float64 { f, _ := v.(float64); return f }

func (f *fakeTelegram) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func TestPartyRule(t *testing.T) {
	for _, c := range []struct {
		out      string
		me, them int
		want     string
	}{
		{"win", 13, 4, "win_big"}, {"win", 13, 11, "win_close"}, {"win", 13, 8, "win"}, {"win", 16, 13, "win_ot"},
		{"loss", 3, 13, "loss_big"}, {"loss", 11, 13, "loss_close"}, {"loss", 8, 13, "loss"}, {"loss", 14, 16, "loss_ot"},
		{"tie", 12, 12, "tie"},
	} {
		if got := partyRule(c.out, c.me, c.them); got != c.want {
			t.Errorf("%s %d–%d: %s, queria %s", c.out, c.me, c.them, got, c.want)
		}
	}
}

// Comando mandado na Central do Abalo responde lá, mesmo os que não citam a mensagem (/fila).
func TestRespondeNoTopico(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	grupo := Chat{ID: -100, Type: "supergroup", Title: "Bad News Furs"}
	b.handle(context.Background(), Update{Message: &Message{MessageID: 9, Chat: grupo, From: &User{ID: 7}, Text: "/fila", ThreadID: 86810, IsTopic: true}})
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if len(ft.sent) == 0 {
		t.Fatal("não respondeu")
	}
	for _, m := range ft.sent {
		if num(m["message_thread_id"]) != 86810 {
			t.Fatalf("resposta fora do tópico: %v", m)
		}
	}
}
