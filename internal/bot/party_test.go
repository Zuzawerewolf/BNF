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
	Diff(stats.Build(comBoards(w.Snapshot(t0)), t0), s, t0, "https://x")

	t1 := t0.Add(10 * time.Minute)
	w.AddGame(t1, fake.Game{ID: "sozinho-1", Map: "de_dust2", Source: "matchmaking", Ago: 6 * time.Minute,
		Mine: 13, Them: 8, Team: []int{5}, Kills: map[int]int{5: 18}})
	w.AddGame(t1, fake.Game{ID: "dupla-nova", Map: "de_mirage", Source: "matchmaking", Ago: 4 * time.Minute,
		Mine: 13, Them: 9, Team: []int{1, 2}, Kills: map[int]int{1: 22, 2: 10}})
	w.AddGame(t1, fake.Game{ID: "trio-novo", Map: "de_ancient", Source: "matchmaking", Ago: 2 * time.Minute,
		Mine: 13, Them: 7, Team: []int{1, 2, 3}, Kills: map[int]int{1: 24, 2: 11, 3: 16}, Aces: map[int]int{2: 1}})
	snap := comBoards(w.Snapshot(t1))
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
	evs := DiffCom(v, s, t1, "https://x", party.Config{Min: 3, Destaques: true})
	var parties []Event
	for _, e := range evs {
		if strings.HasPrefix(e.Key, "party:") {
			parties = append(parties, e)
		}
	}
	if len(parties) != 1 || !strings.Contains(parties[0].Key, "trio-novo") {
		t.Fatalf("com o mínimo em 3, só a partida com 3 avisa sozinha: %+v", parties)
	}
	text := parties[0].Text
	best := "https://media2.allstar.gg/68c78a274ea698cf9b96a75e/clips/6b1758159fe3c7748460441f.mp4"
	for _, want := range []string{"O melhor do mapa", "<b>Alfa</b>", "ACE de <b>Bravo</b>", "https://x/partida/trio-novo"} {
		if !strings.Contains(text, want) {
			t.Errorf("faltou %q em %s", want, text)
		}
	}
	if strings.Contains(text, "Jogada da partida") || strings.Contains(text, best) {
		t.Fatalf("o clipe sai depois do aviso, não dentro dele: %s", text)
	}
	if parties[0].ClipID != "jogada" || parties[0].ClipPlay != 40 || parties[0].ClipTitle != "AWP 4K on a Force Buy" {
		t.Fatalf("jogada classificada: %+v", parties[0])
	}
	if strings.Contains(text, "%3A") || strings.Contains(text, "persona-") || strings.Contains(text, "outro.mp4") {
		t.Fatalf("texto errado: %s", text)
	}
	if parties[0].URL != "https://x/partida/trio-novo" {
		t.Errorf("botão: %s", parties[0].URL)
	}
	if parties[0].Video != best {
		t.Fatalf("vídeo do aviso: %s", parties[0].Video)
	}

	dupla, msg := PostarDupla(v, "", t1, "https://x", party.Padrao())
	if msg != "" || !strings.Contains(dupla.Text, "O melhor do mapa") || !strings.Contains(dupla.Text, "https://x/partida/dupla-nova") || !strings.Contains(dupla.Key, "dupla-nova") {
		t.Fatalf("pedido da dupla: %q %s", msg, dupla.Text)
	}
	if strings.Contains(dupla.Text, "Jogada da partida") || dupla.Video != "" {
		t.Fatalf("dupla sem clipe não leva frase vazia: %s", dupla.Text)
	}
	if _, msg := PostarDupla(v, "sozinho-1", t1, "https://x", party.Padrao()); !strings.Contains(msg, "não") {
		t.Fatalf("solo: %q", msg)
	}
	if _, msg := PostarDupla(v, "trio-novo", t1, "https://x", party.Padrao()); !strings.Contains(msg, "3 ou mais") {
		t.Fatalf("trio no pedido: %q", msg)
	}

	sem := partyText(v, feedCom(v, "trio-novo"), "https://x", false)
	if strings.Contains(sem, "O melhor do mapa") || strings.Contains(sem, "ACE de") || strings.Contains(sem, "Jogada da partida") || !strings.Contains(sem, "/partida/trio-novo") {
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
	b.view = stats.Build(comBoards(w.Snapshot(now)), now)
	ctx := context.Background()
	b.handle(ctx, Update{Message: &Message{MessageID: 3, Chat: Chat{ID: -100, Type: "group"}, From: &User{ID: 1}, Text: "/postar"}})
	b.handle(ctx, Update{Message: &Message{MessageID: 4, Chat: Chat{ID: -9, Type: "group"}, From: &User{ID: 1}, Text: "/postar"}})
	ok := ft.sentTo(-100)
	if len(ok) != 1 || !strings.Contains(ok[0], "O melhor do mapa") || !strings.Contains(ok[0], "https://x/partida/dupla-cmd") {
		t.Fatalf("grupo assinado: %q", ok)
	}
	ft.mu.Lock()
	var kb string
	for _, m := range ft.sent {
		if strings.Contains(fmt.Sprint(m["text"]), "O melhor do mapa") {
			kb = fmt.Sprint(m["reply_markup"])
		}
	}
	ft.mu.Unlock()
	if !strings.Contains(kb, "Ver a partida") || !strings.Contains(kb, "https://x/partida/dupla-cmd") {
		t.Fatalf("botão: %s", kb)
	}
	fora := ft.sentTo(-9)
	if len(fora) != 1 || !strings.Contains(fora[0], "/assinar") || strings.Contains(fora[0], "O melhor do mapa") {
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
	if strings.Contains(got, "steam_alfa") || strings.Contains(got, "steam_bravo") || strings.Contains(got, "persona-") || !strings.Contains(got, "O melhor do mapa foi <b>Visita</b>") || !strings.Contains(got, "Alfa") {
		t.Fatalf("nome: %s", got)
	}
}

func TestAvisoMandaOVideoDaJogada(t *testing.T) {
	best := "https://media2.allstar.gg/68c78a274ea698cf9b96a75e/clips/jogada.mp4"
	now := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	comClipe := func(url string) *stats.View {
		w := fake.New(now)
		w.AddGame(now, fake.Game{ID: "trio-clip", Map: "de_ancient", Source: "matchmaking", Ago: 2 * time.Minute,
			Mine: 13, Them: 7, Team: []int{1, 2, 3}, Kills: map[int]int{1: 24, 2: 11, 3: 16}})
		snap := comBoards(w.Snapshot(now))
		snap.Clips = []allstar.Clip{{
			ID: "jogada", Title: "AWP 4K", SteamID: fake.ID(1), URL: url,
			Play: 40, Match: "trio-clip", CreatedAt: now,
		}, {
			ID: "pior", Title: "eco", SteamID: fake.ID(2),
			URL: "https://media2.allstar.gg/outro.mp4", Play: 5, Match: "trio-clip", CreatedAt: now,
		}}
		return stats.Build(snap, now)
	}
	ft, b := partyBot(t)
	b.OnView(context.Background(), comClipe(best), now)
	ft.mu.Lock()
	var videos int
	var caption string
	var reply, aviso float64
	for i, m := range ft.sent {
		if m["_video"] != true {
			if aviso == 0 && strings.Contains(fmt.Sprint(m["text"]), "Ver a partida") {
				aviso = float64(101 + i)
			}
			continue
		}
		videos++
		if fmt.Sprint(m["video"]) != best {
			t.Errorf("vídeo errado: %v", m["video"])
		}
		caption = fmt.Sprint(m["caption"])
		if rp, ok := m["reply_parameters"].(map[string]any); ok {
			reply, _ = rp["message_id"].(float64)
		}
	}
	ft.mu.Unlock()
	if videos != 1 || !strings.Contains(caption, "Jogada da partida") || !strings.Contains(caption, "Alfa") || !strings.Contains(caption, "foi o alfa dessa") || !strings.Contains(caption, "A matilha ganhou 13 a 7 na Ancient") || !strings.Contains(caption, best) || strings.Contains(caption, "outro.mp4") {
		t.Fatalf("vídeos=%d legenda=%s", videos, caption)
	}
	if reply == 0 || reply != aviso {
		t.Fatalf("a jogada tinha que responder o aviso %v, veio %v", aviso, reply)
	}

	ft, b = partyBot(t)
	ft.badPhoto = true
	recusado := "https://media2.allstar.gg/clips/recusado.mp4"
	b.OnView(context.Background(), comClipe(recusado), now)
	got := ft.sentTo(-100)
	var achou bool
	for _, text := range got {
		if strings.Contains(text, "Jogada da partida") && strings.Contains(text, recusado) {
			achou = true
		}
	}
	ft.mu.Lock()
	for _, m := range ft.sent {
		if m["_video"] == true {
			t.Fatal("URL recusada ainda saiu como vídeo")
		}
	}
	ft.mu.Unlock()
	if !achou {
		t.Fatalf("fallback sem o link cru: %q", got)
	}

	ft, b = partyBot(t)
	w := fake.New(now)
	w.AddGame(now, fake.Game{ID: "trio-sem", Map: "de_nuke", Source: "matchmaking", Ago: time.Minute,
		Mine: 13, Them: 4, Team: []int{1, 2, 3}, Kills: map[int]int{1: 10, 2: 10, 3: 10}})
	b.OnView(context.Background(), stats.Build(comBoards(w.Snapshot(now)), now), now)
	for _, text := range ft.sentTo(-100) {
		if strings.Contains(text, "Jogada da partida") {
			t.Fatalf("sem clipe: %s", text)
		}
	}

	ft, b = partyBot(t)
	w = fake.New(now)
	w.AddGame(now, fake.Game{ID: "trio-depois", Map: "de_anubis", Source: "matchmaking", Ago: time.Minute,
		Mine: 13, Them: 5, Team: []int{1, 2, 3}, Kills: map[int]int{1: 12, 2: 9, 3: 8}})
	b.OnView(context.Background(), stats.Build(comBoards(w.Snapshot(now)), now), now)
	snap := comBoards(w.Snapshot(now))
	snap.Clips = []allstar.Clip{{
		ID: "tarde", Title: "Deagle 1v3", SteamID: fake.ID(1),
		URL: best, Play: 22, Match: "trio-depois", CreatedAt: now.Add(20 * time.Minute),
	}}
	b.OnView(context.Background(), stats.Build(snap, now.Add(20*time.Minute)), now.Add(20*time.Minute))
	ft.mu.Lock()
	var atrasada, respondeu bool
	for _, m := range ft.sent {
		if m["_video"] != true || fmt.Sprint(m["video"]) != best {
			continue
		}
		cap := fmt.Sprint(m["caption"])
		atrasada = strings.Contains(cap, "Jogada da partida") && strings.Contains(cap, "Alfa") && strings.Contains(cap, "foi o alfa dessa") && strings.Contains(cap, "ganhou 13 a 5 na Anubis")
		if rp, ok := m["reply_parameters"].(map[string]any); ok && rp["message_id"] != nil {
			respondeu = true
		}
	}
	ft.mu.Unlock()
	if !atrasada || !respondeu {
		t.Fatal("clipe que sai depois do aviso não foi respondido na mensagem do jogo")
	}
}

func partyBot(t *testing.T) (*fakeTelegram, *Bot) {
	t.Helper()
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	t.Cleanup(srv.Close)
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{
		TG: tg, Site: "https://x", StatePath: filepath.Join(t.TempDir(), "bot.json"),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	b.Init()
	b.state.Chats[-100] = "grupo"
	b.state.Ready = true
	return ft, b
}

func feedCom(v *stats.View, id string) stats.FeedItem {
	for _, it := range v.Feed {
		if it.MatchID == id {
			return it
		}
	}
	return stats.FeedItem{}
}

func TestDuplaAvisaSozinhaNoPadrao(t *testing.T) {
	w := fake.New(t0)
	s := NewState()
	Diff(stats.Build(comBoards(w.Snapshot(t0)), t0), s, t0, "https://x")
	t1 := t0.Add(10 * time.Minute)
	w.AddGame(t1, fake.Game{ID: "sozinho-2", Map: "de_dust2", Source: "matchmaking", Ago: 6 * time.Minute,
		Mine: 13, Them: 8, Team: []int{5}, Kills: map[int]int{5: 18}})
	w.AddGame(t1, fake.Game{ID: "dupla-perdeu", Map: "de_mirage", Source: "matchmaking", Ago: 4 * time.Minute,
		Mine: 7, Them: 13, Team: []int{1, 2}, Kills: map[int]int{1: 15, 2: 10}})
	evs := Diff(stats.Build(comBoards(w.Snapshot(t1)), t1), s, t1, "https://x")
	var keys []string
	for _, e := range evs {
		if strings.HasPrefix(e.Key, "party:") {
			keys = append(keys, e.Key)
			if !strings.Contains(e.Text, "7 a 13") || !strings.Contains(e.Text, "/partida/dupla-perdeu") {
				t.Errorf("texto da derrota: %s", e.Text)
			}
		}
	}
	if len(keys) != 1 || !strings.Contains(keys[0], "dupla-perdeu") {
		t.Fatalf("dupla tem que avisar sozinha e solo não: %v", keys)
	}
	if again := Diff(stats.Build(comBoards(w.Snapshot(t1)), t1), s, t1.Add(time.Minute), "https://x"); len(again) != 0 {
		t.Fatalf("a mesma partida não avisa duas vezes: %+v", again)
	}
}
