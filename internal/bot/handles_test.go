package bot

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func TestQuemFalaNoGrupoEntraNaJogada(t *testing.T) {
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	t.Cleanup(srv.Close)
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	alfa := &stats.Player{ID: "1", Name: "Alfa", Telegram: "alfa_tg"}
	b := &Bot{TG: tg, StatePath: filepath.Join(t.TempDir(), "bot.json"), Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		state: NewState(), view: &stats.View{Players: []*stats.Player{alfa}, ByID: map[string]*stats.Player{"1": alfa}}}
	b.noteUser(&Message{Chat: Chat{ID: -100, Type: "supergroup"}, From: &User{ID: 7, Username: "alfa_tg"}})
	if got := b.who(b.view, "1"); !strings.Contains(got, "tg://user?id=7") || !strings.Contains(got, "Alfa") {
		t.Fatalf("menção: %s", got)
	}
	b.state.Jogadas = map[string]jogadaPost{"m": {Msgs: map[string]int64{"-100": 5}}}
	b.enviarJogada(context.Background(), "m", "c", 10, "https://media2.allstar.gg/a.mp4", "M4A4 4K", "1", []int64{-100})
	got := ft.sentTo(-100)
	if len(got) != 1 || !strings.Contains(got[0], "Jogada da partida") || !strings.Contains(got[0], "tg://user?id=7") || !strings.Contains(got[0], "M4A4 4K") {
		t.Fatalf("legenda: %q", got)
	}
}

func TestAtosTiraQuemSaiuEMarcaQuemAdministra(t *testing.T) {
	ft := &fakeTelegram{
		admins:  []User{{ID: 7, Username: "alfa_tg"}},
		members: map[int64]string{9: "left"},
		users:   map[int64]User{9: {ID: 9, Username: "bravo_tg"}},
	}
	srv := httptest.NewServer(ft)
	t.Cleanup(srv.Close)
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	alfa := &stats.Player{ID: "1", Name: "Alfa", Telegram: "alfa_tg"}
	bravo := &stats.Player{ID: "2", Name: "Bravo", Telegram: "bravo_tg"}
	v := &stats.View{Players: []*stats.Player{alfa, bravo}, ByID: map[string]*stats.Player{"1": alfa, "2": bravo}}
	b := &Bot{TG: tg, StatePath: filepath.Join(t.TempDir(), "bot.json"), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), state: NewState(), view: v}
	b.state.Chats[-100] = "grupo"
	b.state.Atos["2"] = ato{ID: 9, User: "velho"}
	b.refreshAtos(context.Background(), v)
	if got := b.who(v, "1"); !strings.Contains(got, "tg://user?id=7") {
		t.Fatalf("admin: %s", got)
	}
	if _, ok := b.state.Atos["2"]; ok {
		t.Fatal("quem saiu do grupo continuou marcado")
	}
}

func TestAvisosDePartidaEsperam(t *testing.T) {
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	t.Cleanup(srv.Close)
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{TG: tg, StatePath: filepath.Join(t.TempDir(), "bot.json"), Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		state: NewState(), PartyGap: 40 * time.Millisecond}
	start := time.Now()
	b.sendEvents(context.Background(), []int64{-100}, []Event{
		{Key: "party:a:13", Text: "um"},
		{Key: "party:b:13", Text: "dois"},
	})
	if time.Since(start) < 40*time.Millisecond {
		t.Fatal("os dois avisos saíram juntos")
	}
	if len(ft.sentTo(-100)) != 2 {
		t.Fatalf("avisos: %q", ft.sentTo(-100))
	}
}
