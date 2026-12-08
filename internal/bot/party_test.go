package bot

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/party"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

func TestPartySoComTresEDuplaSobPedido(t *testing.T) {
	w := fake.New(t0)
	s := NewState()
	Diff(stats.Build(w.Snapshot(t0), t0), s, t0, "https://x")

	t1 := t0.Add(10 * time.Minute)
	w.AddGame(t1, fake.Game{ID: "sozinho-1", Map: "de_dust2", Source: "matchmaking", Ago: 6 * time.Minute,
		Mine: 13, Them: 8, Team: []int{5}, Kills: map[int]int{5: 18}})
	w.AddGame(t1, fake.Game{ID: "dupla-nova", Map: "de_mirage", Source: "matchmaking", Ago: 4 * time.Minute,
		Mine: 13, Them: 9, Team: []int{1, 2}, Kills: map[int]int{1: 22, 2: 10}})
	w.AddGame(t1, fake.Game{ID: "trio-novo", Map: "de_ancient", Source: "matchmaking", Ago: 2 * time.Minute,
		Mine: 13, Them: 7, Team: []int{1, 2, 3}, Kills: map[int]int{1: 24, 2: 11, 3: 16}, Aces: map[int]int{2: 1}})
	snap := w.Snapshot(t1)
	snap.Clips = []allstar.Clip{{
		ID: "jogada", Title: "AWP 4K on a Force Buy", SteamID: fake.ID(1),
		URL:   "https://media2.allstar.gg/68c78a274ea698cf9b96a75e/clips/6b1758159fe3c7748460441f.mp4",
		Thumb: "https://media2.allstar.gg/t.jpg", Play: 40, Match: "trio-novo", CreatedAt: t1,
	}, {
		ID: "pior", Title: "eco", SteamID: fake.ID(2),
		URL: "https://media2.allstar.gg/outro.mp4", Thumb: "https://media2.allstar.gg/t.jpg",
		Play: 5, Match: "trio-novo", CreatedAt: t1,
	}}
	v := stats.Build(snap, t1)
	evs := Diff(v, s, t1, "https://x")
	var parties []Event
	for _, e := range evs {
		if strings.HasPrefix(e.Key, "party:") {
			parties = append(parties, e)
		}
	}
	if len(parties) != 1 || !strings.Contains(parties[0].Key, "trio-novo") {
		t.Fatalf("só a partida com 3 avisa sozinha: %+v", parties)
	}
	text := parties[0].Text
	for _, want := range []string{"Melhor da partida", "<b>Alfa</b>", "ACE de <b>Bravo</b>", "https://x/partida/trio-novo", "Jogada da partida", "https://media2.allstar.gg/68c78a274ea698cf9b96a75e/clips/6b1758159fe3c7748460441f.mp4", "AWP 4K on a Force Buy"} {
		if !strings.Contains(text, want) {
			t.Errorf("faltou %q em %s", want, text)
		}
	}
	if strings.Contains(text, "%3A") || strings.Contains(text, "persona-") || strings.Contains(text, "outro.mp4") {
		t.Fatalf("texto errado: %s", text)
	}
	if parties[0].URL != "https://x/partida/trio-novo" {
		t.Errorf("botão: %s", parties[0].URL)
	}

	dupla, msg := PostarDupla(v, "", t1, "https://x", party.Padrao())
	if msg != "" || !strings.Contains(dupla.Text, "Melhor da partida") || !strings.Contains(dupla.Text, "https://x/partida/dupla-nova") || !strings.Contains(dupla.Key, "dupla-nova") {
		t.Fatalf("pedido da dupla: %q %s", msg, dupla.Text)
	}
	if strings.Contains(dupla.Text, "Jogada da partida") {
		t.Fatalf("dupla sem clipe não leva frase vazia: %s", dupla.Text)
	}
	if _, msg := PostarDupla(v, "sozinho-1", t1, "https://x", party.Padrao()); !strings.Contains(msg, "não") {
		t.Fatalf("solo: %q", msg)
	}
	if _, msg := PostarDupla(v, "trio-novo", t1, "https://x", party.Padrao()); !strings.Contains(msg, "3 ou mais") {
		t.Fatalf("trio no pedido: %q", msg)
	}

	sem := partyText(v, feedCom(v, "trio-novo"), "https://x", false)
	if strings.Contains(sem, "Melhor da partida") || strings.Contains(sem, "ACE de") || !strings.Contains(sem, "Jogada da partida") || !strings.Contains(sem, "/partida/trio-novo") {
		t.Fatalf("destaque desligado: %s", sem)
	}
}

func TestPostarSoNoChatAssinado(t *testing.T) {
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{TG: tg, StatePath: filepath.Join(t.TempDir(), "bot.json"), Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	b.Init()
	b.state.Chats[-100] = "grupo"
	b.state.Ready = true
	now := time.Now().UTC()
	w := fake.New(now)
	w.AddGame(now, fake.Game{ID: "dupla-cmd", Map: "de_nuke", Source: "matchmaking", Ago: time.Minute,
		Mine: 13, Them: 5, Team: []int{1, 2}, Kills: map[int]int{1: 19, 2: 8}})
	b.view = stats.Build(w.Snapshot(now), now)
	ctx := context.Background()
	b.handle(ctx, Update{Message: &Message{MessageID: 3, Chat: Chat{ID: -100, Type: "group"}, From: &User{ID: 1}, Text: "/postar"}})
	b.handle(ctx, Update{Message: &Message{MessageID: 4, Chat: Chat{ID: -9, Type: "group"}, From: &User{ID: 1}, Text: "/postar"}})
	ok := ft.sentTo(-100)
	if len(ok) != 1 || !strings.Contains(ok[0], "Melhor da partida") || !strings.Contains(ok[0], "https://x/partida/dupla-cmd") {
		t.Fatalf("grupo assinado: %q", ok)
	}
	ft.mu.Lock()
	var kb string
	for _, m := range ft.sent {
		if strings.Contains(fmt.Sprint(m["text"]), "Melhor da partida") {
			kb = fmt.Sprint(m["reply_markup"])
		}
	}
	ft.mu.Unlock()
	if !strings.Contains(kb, "Ver a partida") || !strings.Contains(kb, "https://x/partida/dupla-cmd") {
		t.Fatalf("botão: %s", kb)
	}
	fora := ft.sentTo(-9)
	if len(fora) != 1 || !strings.Contains(fora[0], "/assinar") || strings.Contains(fora[0], "Melhor da partida") {
		t.Fatalf("chat de fora: %q", fora)
	}
}

func TestNomeDaMatilhaNoDestaque(t *testing.T) {
	r1, r2 := 0.2, 0.9
	v := &stats.View{
		ByID: map[string]*stats.Player{
			"1": {ID: "1", Name: "Alfa", Persona: "persona-01"},
			"2": {ID: "2", Name: "Bravo", Persona: "persona-02"},
		},
		Boards: map[string]store.MatchBoard{
			"m": {ID: "m", Players: []store.BoardPlayer{
				{ID: "1", Name: "steam_alfa", Kills: 10, Rating: &r1},
				{ID: "2", Name: "steam_bravo", Kills: 8, Rating: &r2},
				{ID: "fora", Name: "Visita", Kills: 30, Rating: &r2},
			}},
		},
	}
	// Visita e Bravo empatam no rating; o nome desempata. Bravo vem antes de Visita.
	it := stats.FeedItem{MatchID: "m", Map: "de_mirage", Outcome: "win", MyScore: 13, TheirScore: 9,
		Players: []stats.FeedPlayer{{ID: "1", Kills: 10, Deaths: 12, Rating: &r1}, {ID: "2", Kills: 8, Deaths: 14, Rating: &r2}, {ID: "3", Kills: 4, Deaths: 15}}}
	v.ByID["3"] = &stats.Player{ID: "3", Name: "Charlie"}
	got := partyText(v, it, "https://x", true)
	if strings.Contains(got, "steam_alfa") || strings.Contains(got, "steam_bravo") || strings.Contains(got, "persona-") || !strings.Contains(got, "Melhor da partida: <b>Visita</b>") || !strings.Contains(got, "Alfa") {
		t.Fatalf("nome: %s", got)
	}
}

func feedCom(v *stats.View, id string) stats.FeedItem {
	for _, it := range v.Feed {
		if it.MatchID == id {
			return it
		}
	}
	return stats.FeedItem{}
}
