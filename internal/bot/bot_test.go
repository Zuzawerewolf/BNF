package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

var t0 = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func keys(evs []Event) map[string]bool {
	out := map[string]bool{}
	for _, e := range evs {
		out[strings.SplitN(e.Key, ":", 2)[0]] = true
	}
	return out
}

func TestDiffFirstRunIsSilent(t *testing.T) {
	v := stats.Build(fake.New(t0).Snapshot(t0), t0)
	s := NewState()
	if evs := Diff(v, s, t0, "https://x"); len(evs) != 0 {
		t.Fatalf("primeira rodada não pode avisar nada, veio %d eventos", len(evs))
	}
	if !s.Ready || s.Leaders["nota"] != fake.ID(1) {
		t.Fatalf("primeira rodada tem que registrar o estado: %+v", s.Leaders)
	}
}

func TestDiffEventsAndDedupe(t *testing.T) {
	w := fake.New(t0)
	s := NewState()
	Diff(stats.Build(w.Snapshot(t0), t0), s, t0, "https://x")

	t1 := t0.Add(10 * time.Minute)
	w.Mutate(func(w *fake.World) {
		aim, prem := 99.0, 10100.0
		w.Players[fake.ID(2)].Profile.Rating.Aim = &aim
		w.Players[fake.ID(3)].Profile.Ranks.Premier = &prem
	})
	w.AddGame(t1, fake.Game{ID: "nova-party", Map: "de_ancient", Source: "matchmaking", Ago: 5 * time.Minute,
		Mine: 13, Them: 4, Team: []int{1, 2, 3}, Kills: map[int]int{1: 20, 2: 15, 3: 31}, Aces: map[int]int{2: 1}})
	v := stats.Build(comBoards(w.Snapshot(t1)), t1)

	evs := Diff(v, s, t1, "https://x")
	got := keys(evs)
	for _, k := range []string{"prem", "ace", "bomb", "party"} {
		if !got[k] {
			t.Errorf("faltou evento %q; veio %v", k, got)
		}
	}
	// O Bravo passou a ter o maior Aim e o Charlie o maior Premier, mas troca de líder em
	// ranking que não é a Nota do Grupo não avisa mais.
	if got["lead"] {
		t.Errorf("troca de líder fora da Nota do Grupo virou aviso: %v", got)
	}
	tag := regexp.MustCompile(`</?([a-z]+)`)
	for _, e := range evs {
		for _, m := range tag.FindAllStringSubmatch(e.Text, -1) {
			if !map[string]bool{"b": true, "i": true, "a": true, "code": true}[m[1]] {
				t.Errorf("tag <%s> não é aceita pelo HTML do Telegram: %s", m[1], e.Text)
			}
		}
	}
	if again := Diff(v, s, t1.Add(time.Minute), "https://x"); len(again) != 0 {
		t.Errorf("mesma visão de novo não pode repetir aviso: %v", keys(again))
	}
	var party Event
	for _, e := range evs {
		if strings.HasPrefix(e.Key, "party:") {
			party = e
		}
	}
	if party.URL != "https://x/partida/nova-party" {
		t.Errorf("o botão da party tinha que abrir a partida, veio %q", party.URL)
	}
	kb := eventsKeyboard("https://x", evs)
	if kb[0][0].Text != "Ver a partida" || kb[0][0].URL != "https://x/partida/nova-party" {
		t.Errorf("botão: %+v", kb[0][0])
	}
}

func TestDiffStreakMilestones(t *testing.T) {
	w := fake.New(t0)
	s := NewState()
	Diff(stats.Build(w.Snapshot(t0), t0), s, t0, "https://x")
	// A última do Delta foi derrota (duo-0, do outro lado); 5 vitórias novas fecham a sequência.
	for i := range 5 {
		w.AddGame(t0, fake.Game{ID: "d" + string(rune('a'+i)), Map: "de_nuke", Source: "matchmaking", Ago: time.Duration(5-i) * time.Minute,
			Mine: 13, Them: 2, Team: []int{4}, Kills: map[int]int{4: 12}})
	}
	t1 := t0.Add(time.Minute)
	v := stats.Build(w.Snapshot(t1), t1)
	if p := v.ByID[fake.ID(4)]; p.Streak != 5 {
		t.Fatalf("Delta: sequência %d, queria 5", p.Streak)
	}
	if !keys(Diff(v, s, t1, "https://x"))["ws"] {
		t.Error("5 vitórias seguidas tem que avisar")
	}
}

func TestEscapesNames(t *testing.T) {
	w := fake.New(t0)
	w.Players[fake.ID(1)].Friend.Nome = "<b>Alfa & cia</b>"
	v := stats.Build(w.Snapshot(t0), t0)
	b := &Bot{Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil)), state: NewState()}
	for _, cmd := range []string{"top", "partidas", "dupla"} {
		out := b.Reply(cmd, "", Chat{}, v)
		if strings.Contains(out, "<b>Alfa") || !strings.Contains(out, "&lt;b&gt;Alfa &amp; cia") {
			t.Errorf("/%s não escapou o nome: %s", cmd, out)
		}
	}
}

func TestReplies(t *testing.T) {
	v := stats.Build(fake.New(t0).Snapshot(t0), t0)
	b := &Bot{Site: "https://x", username: "BadNewsFursapp", StatePath: filepath.Join(t.TempDir(), "bot.json"), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	b.Init()
	cases := map[string][]string{
		"ajuda":           {"<b>Bad News Furs</b>, o bot da matilha", "/assinar", "@BadNewsFursapp"},
		"top":             {"Nota do Grupo", "Alfa", "1."},
		"rank aim":        {"Aim", "Alfa"},
		"rank reaction":   {"menor é melhor", "Eco"},
		"rank xyz":        {"Não conheço"},
		"jogador bravo":   {"Bravo", "View on Leetify"},
		"jogador foxtrot": {"privado"},
		"jogador":         {"Manda o nome"},
		"partidas":        {"Últimas partidas"},
		"dupla":           {"Alfa + Bravo", "5 de 6"},
		"mapas":           {"Onde a matilha ganha"},
	}
	for in, wants := range cases {
		cmd, arg, _ := strings.Cut(in, " ")
		out := b.Reply(cmd, arg, Chat{ID: 1}, v)
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("/%s: faltou %q em %q", in, want, out)
			}
		}
	}
	if out := b.Reply("meme", "", Chat{}, v); out == "" {
		t.Error("/meme vazio")
	}
	if out := b.Reply("top", "", Chat{}, nil); !strings.Contains(out, "buscando") {
		t.Errorf("sem dados ainda, /top deveria pedir para esperar: %q", out)
	}
	if out := b.Reply("desconhecido", "", Chat{}, v); out != "" {
		t.Errorf("comando desconhecido fica quieto, veio %q", out)
	}
}

func TestComposeLimit(t *testing.T) {
	var evs []Event
	for i := range 9 {
		evs = append(evs, Event{Key: string(rune('a' + i)), Text: "x", Prio: 9 - i})
	}
	out := compose(evs)
	if strings.Count(out, "x") != maxEventsPerMessage || !strings.Contains(out, "E mais 3") {
		t.Errorf("mensagem tem que cortar em %d e contar o resto: %q", maxEventsPerMessage, out)
	}
}

// fakeTelegram responde getMe, getUpdates (uma vez) e grava cada sendMessage.
type fakeTelegram struct {
	mu       sync.Mutex
	updates  []Update
	sent     []map[string]any
	edits    []map[string]any
	deleted  int
	inline   []map[string]any
	toasts   []string
	files    map[string][]byte // file_id -> conteúdo
	members  map[int64]string  // user_id -> status no grupo
	users    map[int64]User
	admins   []User
	block    int // responde 403 para este chat
	badPhoto bool
	answered int
	slowDown bool // responde 429 a toda edição
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	json.NewDecoder(r.Body).Decode(&body)
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(v any) { json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": v}) }
	if strings.Contains(r.URL.Path, "/file/bot") {
		w.Write(f.files[method])
		return
	}
	switch method {
	case "setMyDescription", "setMyShortDescription":
		reply(true)
	case "getFile":
		id, _ := body["file_id"].(string)
		reply(map[string]any{"file_id": id, "file_path": "videos/" + id})
	case "getChatMember":
		id := int64(body["user_id"].(float64))
		st := f.members[id]
		if st == "" {
			st = "left"
		}
		u := User{ID: id}
		if f.users != nil {
			if x, ok := f.users[id]; ok {
				u = x
			}
		}
		reply(map[string]any{"status": st, "user": u})
	case "getChatAdministrators":
		out := make([]any, 0, len(f.admins))
		for _, u := range f.admins {
			out = append(out, map[string]any{"status": "administrator", "user": u})
		}
		reply(out)
	case "editMessageText", "editMessageMedia":
		if f.slowDown {
			json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 429, "description": "Too Many Requests: retry after 5", "parameters": map[string]any{"retry_after": 5}})
			return
		}
		body["_method"] = method
		f.edits = append(f.edits, body)
		reply(true)
	case "deleteMessage":
		f.deleted++
		reply(true)
	case "answerInlineQuery":
		for _, r := range body["results"].([]any) {
			f.inline = append(f.inline, r.(map[string]any))
		}
		reply(true)
	case "getMe":
		reply(User{ID: 1, Username: "BadNewsFursapp"})
	case "setMyCommands":
		reply(true)
	case "getUpdates":
		ups := f.updates
		f.updates = nil
		if len(ups) == 0 {
			time.Sleep(20 * time.Millisecond)
		}
		reply(ups)
	case "sendMessage", "sendPhoto", "sendVideo":
		if int(body["chat_id"].(float64)) == f.block {
			json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 403, "description": "Forbidden: bot was kicked"})
			return
		}
		if method == "sendPhoto" || method == "sendVideo" {
			if f.badPhoto || (method == "sendVideo" && body["video"] == "ruim") {
				json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: wrong file identifier/HTTP URL specified"})
				return
			}
			body["text"] = body["caption"]
			body["_photo"] = method == "sendPhoto"
			body["_video"] = method == "sendVideo"
		}
		f.sent = append(f.sent, body)
		reply(map[string]any{"message_id": 100 + len(f.sent)})
	case "answerCallbackQuery":
		f.answered++
		if t, ok := body["text"].(string); ok {
			f.toasts = append(f.toasts, t)
		}
		reply(true)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeTelegram) sentTo(chat int64) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, m := range f.sent {
		if int64(m["chat_id"].(float64)) == chat {
			out = append(out, m["text"].(string))
		}
	}
	return out
}

func TestMenuButtonsAndPhotos(t *testing.T) {
	ft := &fakeTelegram{updates: []Update{
		{UpdateID: 1, Message: &Message{MessageID: 1, Chat: Chat{ID: -100, Type: "group"}, Text: "/menu"}},
		{UpdateID: 2, CallbackQuery: &CallbackQuery{ID: "q1", Data: "c:top", Message: &Message{MessageID: 9, Chat: Chat{ID: -100, Type: "group"}}}},
		{UpdateID: 3, CallbackQuery: &CallbackQuery{ID: "q2", Data: "r:aim", Message: &Message{MessageID: 9, Chat: Chat{ID: -100, Type: "group"}}}},
		{UpdateID: 4, CallbackQuery: &CallbackQuery{ID: "q3", Data: "c:assinar", Message: &Message{MessageID: 9, Chat: Chat{ID: -100, Type: "group"}}}},
	}}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{TG: tg, StatePath: filepath.Join(t.TempDir(), "bot.json"), Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	b.Init()
	w := fake.New(t0)
	snap := w.Snapshot(t0)
	for id, p := range snap.Steam {
		p.AvatarFull = "https://avatars.steamstatic.com/" + id + "_full.jpg"
		snap.Steam[id] = p
	}
	b.OnView(context.Background(), stats.Build(snap, t0), t0)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.Run(ctx); close(done) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		b.mu.Lock()
		off := b.state.Offset
		b.mu.Unlock()
		if off == 5 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	ft.mu.Lock()
	sent, answered := ft.sent, ft.answered
	ft.mu.Unlock()
	if len(sent) != 3 {
		t.Fatalf("queria menu, top e rank; veio %d mensagens", len(sent))
	}
	if sent[0]["reply_markup"] == nil || !strings.Contains(sent[0]["text"].(string), "Quem tá carregando") {
		t.Errorf("menu sem botões: %v", sent[0])
	}
	if sent[1]["_photo"] != true || !strings.Contains(sent[1]["photo"].(string), fake.ID(1)) {
		t.Errorf("/top tinha que sair com a foto do alfa: %v", sent[1])
	}
	if !strings.Contains(sent[2]["text"].(string), "Aim") {
		t.Errorf("botão de rank devia mostrar Aim: %v", sent[2]["text"])
	}
	if answered != 3 {
		t.Errorf("todo clique precisa de answerCallbackQuery; respondidos %d", answered)
	}
	b.mu.Lock()
	_, sub := b.state.Chats[-100]
	b.mu.Unlock()
	if sub {
		t.Error("botão não pode assinar o chat sem o comando")
	}
}

func TestPhotoFallsBackToText(t *testing.T) {
	ft := &fakeTelegram{badPhoto: true}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	if _, err := tg.SendOut(context.Background(), 7, Out{Text: "oi", Photo: "https://x/y.jpg"}, 0); err != nil {
		t.Fatal(err)
	}
	if got := ft.sentTo(7); len(got) != 1 || got[0] != "oi" {
		t.Errorf("foto recusada tinha que virar texto: %q", got)
	}
}

func TestRunSubscribeAndBroadcast(t *testing.T) {
	ft := &fakeTelegram{block: -300, updates: []Update{
		{UpdateID: 10, Message: &Message{MessageID: 1, Chat: Chat{ID: -100, Type: "group", Title: "Matilha"}, Text: "/assinar@BadNewsFursapp"}},
		{UpdateID: 11, Message: &Message{MessageID: 2, Chat: Chat{ID: -200, Type: "group"}, Text: "/top@outrobot"}},
		{UpdateID: 12, Message: &Message{MessageID: 3, Chat: Chat{ID: -300, Type: "group"}, Text: "/assinar"}},
		{UpdateID: 13, Message: &Message{MessageID: 4, Chat: Chat{ID: -100, Type: "group"}, Text: "oi gente"}},
	}}
	srv := httptest.NewServer(ft)
	defer srv.Close()

	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	path := filepath.Join(t.TempDir(), "bot.json")
	b := &Bot{TG: tg, StatePath: path, Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	b.Init()

	w := fake.New(t0)
	b.OnView(context.Background(), stats.Build(w.Snapshot(t0), t0), t0)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.Run(ctx); close(done) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		b.mu.Lock()
		off := b.state.Offset
		b.mu.Unlock()
		if off == 14 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	if got := ft.sentTo(-100); len(got) != 1 || !strings.Contains(got[0], "Pronto") {
		t.Fatalf("/assinar no grupo -100 devia responder uma vez: %q", got)
	}
	if got := ft.sentTo(-200); len(got) != 0 {
		t.Errorf("comando para outro bot tem que ser ignorado: %q", got)
	}
	b.mu.Lock()
	_, kept := b.state.Chats[-300]
	b.mu.Unlock()
	if kept {
		t.Error("chat que respondeu 403 tem que sair da lista")
	}

	t1 := t0.Add(10 * time.Minute)
	w.AddGame(t1, fake.Game{ID: "ace-novo", Map: "de_anubis", Source: "matchmaking", Ago: time.Minute,
		Mine: 13, Them: 9, Team: []int{5}, Kills: map[int]int{5: 22}, Aces: map[int]int{5: 1}})
	b.OnView(context.Background(), stats.Build(w.Snapshot(t1), t1), t1)
	got := ft.sentTo(-100)
	if len(got) != 2 || !strings.Contains(got[1], "Eco") {
		t.Fatalf("ACE novo devia chegar no grupo assinado: %q", got)
	}

	// Estado salvo em disco: outra instância começa sabendo o que já foi avisado.
	b2 := &Bot{TG: tg, StatePath: path, Site: "https://x", Log: b.Log}
	b2.Init()
	if b2.state.Offset != 14 || b2.state.Chats[-100] == "" {
		t.Errorf("estado não persistiu: offset=%d chats=%v", b2.state.Offset, b2.state.Chats)
	}
	b2.OnView(context.Background(), stats.Build(w.Snapshot(t1), t1), t1.Add(time.Minute))
	if n := len(ft.sentTo(-100)); n != 2 {
		t.Errorf("reinício não pode repetir aviso; mensagens no grupo: %d", n)
	}
}

func TestWeekClipSendsOnceUntilANewWeekHasANewPlay(t *testing.T) {
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{TG: tg, StatePath: filepath.Join(t.TempDir(), "bot.json"), Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	b.Init()
	b.state.Chats[-100] = "grupo"
	b.state.Ready = true

	old := time.Date(2026, 10, 18, 4, 0, 0, 0, time.UTC)
	view := func(id string, at time.Time) *stats.View {
		return &stats.View{
			ByID: map[string]*stats.Player{"1": {ID: "1", Name: "Acey"}},
			Week: &allstar.Week{
				Clip: allstar.Clip{ID: id, Title: "Anubis AK-47 1V2 4K Clutch", SteamID: "1", URL: "https://media2.allstar.gg/" + id + ".mp4", Thumb: "https://media2.allstar.gg/" + id + ".jpg", CreatedAt: at, Play: 175},
				From: at.Add(-7 * 24 * time.Hour), To: at,
			},
		}
	}
	now := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	b.OnView(context.Background(), view("velho", old), now)
	b.OnView(context.Background(), view("velho", old), now.Add(time.Hour))
	got := ft.sentTo(-100)
	if len(got) != 1 || !strings.Contains(got[0], "Clip da semana") || !strings.Contains(got[0], "Acey") || !strings.Contains(got[0], "11/10") || strings.Contains(got[0], "A conta leva") {
		t.Fatalf("primeiro aviso: %q", got)
	}
	ft.mu.Lock()
	if ft.sent[0]["_video"] != true {
		t.Fatal("tinha que ir como vídeo")
	}
	ft.mu.Unlock()

	b.OnView(context.Background(), view("velho", old), now.Add(8*24*time.Hour))
	if n := len(ft.sentTo(-100)); n != 1 {
		t.Fatalf("a semana seguinte não pode repetir o clip velho: %d", n)
	}
	fresh := now.Add(8 * 24 * time.Hour)
	b.OnView(context.Background(), view("novo", fresh.Add(-24*time.Hour)), fresh)
	got = ft.sentTo(-100)
	if len(got) != 2 || !strings.Contains(got[1], "Clip da semana") {
		t.Fatalf("clip novo da semana: %q", got)
	}
}

func TestWeekDoesNotPostNewClipsMidWeek(t *testing.T) {
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{TG: tg, StatePath: filepath.Join(t.TempDir(), "bot.json"), Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	b.Init()
	b.state.Chats[-100] = "grupo"
	b.state.Ready = true
	now := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	b.state.WeekKey = isoWeek(now)
	b.state.WeekClip = "ja"
	b.OnView(context.Background(), &stats.View{
		ByID: map[string]*stats.Player{"1": {ID: "1", Name: "Acey"}, "2": {ID: "2", Name: "Shine"}},
		Week: &allstar.Week{
			Clip: allstar.Clip{ID: "ja", Title: "já foi", SteamID: "1", URL: "https://media2.allstar.gg/ja.mp4", CreatedAt: now.Add(-48 * time.Hour), Play: 200},
			Latest: []allstar.Clip{
				{ID: "ja", Title: "já foi", SteamID: "1", URL: "https://media2.allstar.gg/ja.mp4", CreatedAt: now.Add(-48 * time.Hour)},
				{ID: "novo", Title: "Mirage 1v4", SteamID: "2", URL: "https://media2.allstar.gg/novo.mp4", CreatedAt: now.Add(-time.Hour)},
			},
		},
	}, now)
	if got := ft.sentTo(-100); len(got) != 0 {
		t.Fatalf("clipe novo no meio da semana foi pro grupo: %q", got)
	}
}

func TestWeekSendsEveryClipAsVideo(t *testing.T) {
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{TG: tg, StatePath: filepath.Join(t.TempDir(), "bot.json"), Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	b.Init()
	b.state.Chats[-100] = "grupo"
	b.state.Ready = true
	at := time.Date(2026, 10, 18, 4, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC)
	b.OnView(context.Background(), &stats.View{
		ByID: map[string]*stats.Player{"1": {ID: "1", Name: "Acey"}, "2": {ID: "2", Name: "Shine"}},
		Week: &allstar.Week{
			Clip: allstar.Clip{ID: "ace", Title: "Anubis 4K", SteamID: "1", URL: "https://media2.allstar.gg/ace.mp4", Thumb: "https://media2.allstar.gg/ace.jpg", CreatedAt: at, Play: 175},
			Latest: []allstar.Clip{
				{ID: "ace", Title: "Anubis 4K", SteamID: "1", URL: "https://media2.allstar.gg/ace.mp4", CreatedAt: at, Play: 175},
				{ID: "shine", Title: "Inferno 4K", SteamID: "2", URL: "https://media2.allstar.gg/shine.mp4", Thumb: "https://media2.allstar.gg/shine.jpg", CreatedAt: at.Add(-time.Hour), Play: 80},
			},
			From: at.Add(-7 * 24 * time.Hour), To: at,
		},
	}, now)
	got := ft.sentTo(-100)
	if len(got) != 2 || !strings.Contains(got[0], "Clip da semana") || !strings.Contains(got[0], "Acey") || !strings.Contains(got[1], "Shine") || !strings.Contains(got[1], "Inferno") {
		t.Fatalf("um vídeo por clip: %q", got)
	}
	ft.mu.Lock()
	defer ft.mu.Unlock()
	for _, m := range ft.sent {
		if m["_video"] != true || m["_photo"] == true || m["photo"] != nil {
			t.Fatalf("saiu capa no lugar do vídeo: %#v", m)
		}
	}
}

func TestClipMentionUsesTheTelegramHandle(t *testing.T) {
	v := &stats.View{ByID: map[string]*stats.Player{"1": {ID: "1", Name: "Acey", Telegram: "aceyfox"}}}
	if got := clipWho(v, "1"); got != "@aceyfox" {
		t.Fatalf("menção: %s", got)
	}
	v.ByID["1"].Telegram = ""
	if got := clipWho(v, "1"); got != "<b>Acey</b>" {
		t.Fatalf("sem telegram fica o nome: %s", got)
	}
	v.ByID["1"].Telegram = "123456789"
	if got := clipWho(v, "1"); !strings.Contains(got, "tg://user?id=123456789") {
		t.Fatalf("id numérico: %s", got)
	}
}

func TestTeamInviteSendsOnce(t *testing.T) {
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{TG: tg, StatePath: filepath.Join(t.TempDir(), "bot.json"), Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	b.Init()
	b.state.Chats[-100] = "grupo"
	b.SendTeamInvite(context.Background())
	b.SendTeamInvite(context.Background())
	got := ft.sentTo(-100)
	if len(got) != 1 || !strings.Contains(got[0], "Entrar no time") || !strings.Contains(got[0], "allstar.gg/team/bad-news-furs/") {
		t.Fatalf("convite: %q", got)
	}
	if !b.state.TeamInvite {
		t.Fatal("o convite tinha que ficar marcado")
	}
}

func TestClipRequestStaysWithThePerson(t *testing.T) {
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{
		TG: tg, Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		view: &stats.View{
			ByID: map[string]*stats.Player{"1": {ID: "1", Name: "Acey"}},
			Clips: []allstar.Clip{
				{ID: "ok", Title: "Ace na Mirage", SteamID: "1", URL: "https://media2.allstar.gg/ok.mp4"},
				{ID: "ruim", Title: "fora", SteamID: "1", URL: "https://evil.example/x.mp4"},
			},
		},
	}
	ctx := context.Background()
	ask := func(chat int64, kind, text string) {
		b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: Chat{ID: chat, Type: kind}, From: &User{ID: 7}, Text: text}})
	}
	ask(42, "private", "/start c_ok")
	ask(-100, "supergroup", "/start c_ok")
	ask(42, "private", "/start c_ruim")
	ask(42, "private", "/start c_ok")
	if n := len(ft.sentTo(-100)); n != 0 {
		t.Fatalf("o grupo recebeu %d mensagens", n)
	}
	got := ft.sentTo(42)
	ft.mu.Lock()
	videos := 0
	for _, m := range ft.sent {
		if m["_video"] == true {
			videos++
		}
	}
	ft.mu.Unlock()
	if videos != 0 || len(got) != 2 {
		t.Fatalf("vídeos=%d mensagens=%q", videos, got)
	}
	if !strings.Contains(got[0], "Acey") || !strings.Contains(got[0], "grupo") || !strings.Contains(got[1], "Não achei") {
		t.Fatalf("respostas: %q", got)
	}
}

func TestEncaminharMandaOVideoCru(t *testing.T) {
	rawURL := "https://media2.allstar.gg/661071a66db2683b4c7944cc/clips/6b175ccccaac6c525ea0e36d.mp4"
	id := "6b175ccccaac6c525ea0e36d"
	title := "Allstar Autocapture: M4A4 4K"
	want := "<b>GW</b> · M4A4 4K"
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{
		TG: tg, Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		state: &State{Chats: map[int64]string{-100: "grupo"}},
		view: &stats.View{
			ByID: map[string]*stats.Player{"9": {ID: "9", Name: "GW"}},
			Clips: []allstar.Clip{{
				ID: id, Title: title, SteamID: "9", URL: rawURL,
			}},
		},
	}
	ctx := context.Background()
	priv := &Message{MessageID: 1, Chat: Chat{ID: 42, Type: "private"}, From: &User{ID: 7, Username: "acey"}}
	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: priv.Chat, From: priv.From, Text: "/start c_" + id}})
	b.handle(ctx, Update{Message: &Message{MessageID: 2, Chat: Chat{ID: -100, Type: "supergroup"}, From: priv.From, Text: "/start c_" + id}})
	ft.mu.Lock()
	if len(ft.sent) != 1 || ft.sent[0]["_video"] == true {
		t.Fatalf("o start não pode mandar vídeo: %#v", ft.sent)
	}
	ask := ft.sent[0]
	text, _ := ask["text"].(string)
	if !strings.Contains(text, want) || strings.Contains(text, "%3A") || strings.Contains(text, "+") {
		t.Fatalf("confirmação: %q", text)
	}
	yes := callbackNamed(t, ask, "Manda aqui")
	ft.mu.Unlock()
	if len(ft.sentTo(-100)) != 0 {
		t.Fatal("o grupo recebeu o clipe")
	}

	msg := &Message{MessageID: 9, Chat: priv.Chat, From: priv.From}
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "q1", From: priv.From, Data: yes, Message: msg}})
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "q2", From: priv.From, Data: yes, Message: msg}})
	ft.mu.Lock()
	videos := 0
	var cap string
	for _, m := range ft.sent {
		if m["_video"] == true {
			videos++
			if m["video"] != rawURL {
				t.Fatalf("url: %v", m["video"])
			}
			cap, _ = m["caption"].(string)
		}
	}
	ft.mu.Unlock()
	if videos != 1 || cap != want || strings.Contains(cap, "%3A") {
		t.Fatalf("vídeos=%d legenda=%q", videos, cap)
	}
	if len(ft.sentTo(-100)) != 0 {
		t.Fatal("enviar aqui também postou no grupo")
	}

	b.view.Clips[0].Title = "100% no eco"
	b.view.Clips[0].ID = "pct"
	b.handle(ctx, Update{Message: &Message{MessageID: 3, Chat: priv.Chat, From: priv.From, Text: "/start c_pct"}})
	ft.mu.Lock()
	var pctAsk map[string]any
	for _, m := range ft.sent {
		if m["_video"] != true && strings.Contains(fmt.Sprint(m["text"]), "100%") {
			pctAsk = m
		}
	}
	ft.mu.Unlock()
	if pctAsk == nil {
		t.Fatal("sem pergunta do clipe com porcento")
	}
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "q3", From: priv.From, Data: callbackNamed(t, pctAsk, "Manda aqui"), Message: msg}})
	ft.mu.Lock()
	defer ft.mu.Unlock()
	found := false
	for _, m := range ft.sent {
		if m["_video"] == true && m["caption"] == "<b>GW</b> · 100% no eco" {
			found = true
			if strings.Contains(fmt.Sprint(m["caption"]), "%25") {
				t.Fatalf("porcento escapado: %v", m["caption"])
			}
		}
	}
	if !found {
		t.Fatal("a legenda com % não saiu crua")
	}
}

func TestMandaNoGrupoQuemPediu(t *testing.T) {
	rawURL := "https://media2.allstar.gg/661071a66db2683b4c7944cc/clips/6b175ccccaac6c525ea0e36d.mp4"
	id := "6b175ccccaac6c525ea0e36d"
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{
		TG: tg, Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		state: &State{Chats: map[int64]string{-100: "grupo"}},
		view: &stats.View{
			ByID: map[string]*stats.Player{"9": {ID: "9", Name: "GW"}},
			Clips: []allstar.Clip{{
				ID: id, Title: "Allstar Autocapture: M4A4 4K", SteamID: "9", URL: rawURL,
			}},
		},
	}
	ctx := context.Background()
	from := &User{ID: 7, Username: "acey", FirstName: "Não usar steam"}
	chat := Chat{ID: 42, Type: "private"}
	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: chat, From: from, Text: "/start c_" + id}})
	ft.mu.Lock()
	goBtn := callbackNamed(t, ft.sent[0], "Manda no grupo")
	ft.mu.Unlock()
	if len(ft.sentTo(-100)) != 0 {
		t.Fatal("sem toque o grupo recebeu o clipe")
	}
	msg := &Message{MessageID: 9, Chat: chat, From: from}
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "g1", From: from, Data: goBtn, Message: msg}})
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "g2", From: from, Data: goBtn, Message: msg}})
	got := ft.sentTo(-100)
	if len(got) != 1 || !strings.Contains(got[0], "Pedido por @acey") || strings.Contains(got[0], "Não usar steam") {
		t.Fatalf("quem pediu: %q", got)
	}
	ft.mu.Lock()
	var video any
	nPriv := 0
	for _, m := range ft.sent {
		if int64(m["chat_id"].(float64)) == -100 && m["_video"] == true {
			video = m["video"]
		}
		if int64(m["chat_id"].(float64)) == 42 && m["_video"] == true {
			nPriv++
		}
	}
	ft.mu.Unlock()
	if video != rawURL {
		t.Fatalf("vídeo do grupo: %v", video)
	}
	if nPriv != 0 {
		t.Fatal("postar no grupo também mandou no privado")
	}

	from.Username = ""
	from.FirstName = "Rafa"
	b.view.Clips[0].ID = "outro"
	b.handle(ctx, Update{Message: &Message{MessageID: 3, Chat: chat, From: from, Text: "/start c_outro"}})
	ft.mu.Lock()
	var ask map[string]any
	for i := len(ft.sent) - 1; i >= 0; i-- {
		m := ft.sent[i]
		if int64(m["chat_id"].(float64)) == 42 && m["_video"] != true && strings.Contains(fmt.Sprint(m["reply_markup"]), "g:") {
			ask = m
			break
		}
	}
	ft.mu.Unlock()
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "g3", From: from, Data: callbackNamed(t, ask, "Manda no grupo"), Message: msg}})
	got = ft.sentTo(-100)
	if len(got) != 2 || !strings.Contains(got[1], "Pedido por Rafa") || strings.Contains(got[1], "@") {
		t.Fatalf("sem username: %q", got)
	}
}

func TestCancelarNaoMandaVideo(t *testing.T) {
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{
		TG: tg, Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		state: &State{Chats: map[int64]string{-100: "grupo"}},
		view: &stats.View{Clips: []allstar.Clip{{
			ID: "ok", Title: "Ace", SteamID: "1", URL: "https://media2.allstar.gg/ok.mp4",
		}}},
	}
	ctx := context.Background()
	from := &User{ID: 7}
	chat := Chat{ID: 42, Type: "private"}
	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: chat, From: from, Text: "/start c_ok"}})
	ft.mu.Lock()
	no := callbackNamed(t, ft.sent[0], "Não manda")
	yes := callbackNamed(t, ft.sent[0], "Manda aqui")
	grp := callbackNamed(t, ft.sent[0], "Manda no grupo")
	ft.mu.Unlock()
	msg := &Message{MessageID: 9, Chat: chat, From: from}
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "c1", From: from, Data: no, Message: msg}})
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "c2", From: from, Data: yes, Message: msg}})
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "c3", From: from, Data: grp, Message: msg}})
	ft.mu.Lock()
	defer ft.mu.Unlock()
	for _, m := range ft.sent {
		if m["_video"] == true {
			t.Fatalf("cancelar mandou vídeo: %#v", m)
		}
	}
}

func callbackNamed(t *testing.T, m map[string]any, label string) string {
	t.Helper()
	kb, _ := m["reply_markup"].(map[string]any)
	rows, _ := kb["inline_keyboard"].([]any)
	for _, row := range rows {
		btns, _ := row.([]any)
		for _, raw := range btns {
			btn, _ := raw.(map[string]any)
			if btn["text"] == label {
				s, _ := btn["callback_data"].(string)
				if s == "" {
					t.Fatalf("botão %q sem dados: %#v", label, btn)
				}
				return s
			}
		}
	}
	t.Fatalf("não achei o botão %q em %#v", label, m["reply_markup"])
	return ""
}

func fmtAny(m map[string]any) string {
	b, _ := json.Marshal(m)
	return string(b)
}

// Troca de líder só vira aviso no ranking do BNF (Nota do Grupo), nunca nos do Leetify.
func TestOnlyBNFRankingLeaderAlerts(t *testing.T) {
	if !slices.Equal(watchedLeaders, []string{"nota"}) {
		t.Fatalf("watchedLeaders = %v", watchedLeaders)
	}
	v := stats.Build(fake.New(t0).Snapshot(t0), t0)
	s := NewState()
	Diff(v, s, t0, "https://x")
	// Como se o líder da Nota antes fosse o Bravo: agora é o Alfa, e isso avisa.
	s.Leaders["nota"] = fake.ID(2)
	evs := Diff(v, s, t0.Add(time.Minute), "https://x")
	var lead []Event
	for _, e := range evs {
		if strings.HasPrefix(e.Key, "lead:") {
			lead = append(lead, e)
		}
	}
	if len(lead) != 1 || !strings.HasPrefix(lead[0].Key, "lead:nota:") || !strings.Contains(lead[0].Text, "Nota do Grupo") {
		t.Fatalf("a troca na Nota do Grupo tinha que avisar uma vez: %+v", lead)
	}
}

// O mesmo caso real do lado do bot: o clipe de prorrogação não responde no aviso da Cache.
func TestJogadaNaoVaiParaAPartidaErrada(t *testing.T) {
	end := t0.Add(-3 * time.Hour)
	cache := stats.FeedItem{MatchID: "cache-13-0", At: end, MyScore: 13, TheirScore: 0,
		Players: []stats.FeedPlayer{{ID: fake.ID(1)}}}
	clip := allstar.Clip{ID: "ot", Title: "AK-47 3K in Overtime", SteamID: fake.ID(1),
		URL: "https://media2.allstar.gg/68c7/clips/ot.mp4", Play: 110,
		PlayedAt: end.Add(84 * time.Minute), CreatedAt: end.Add(101 * time.Minute)}
	v := &stats.View{Feed: []stats.FeedItem{cache}, Clips: []allstar.Clip{clip}}
	if c, ok := clipDaPartida(v, cache); ok {
		t.Fatalf("o clipe da Mirage foi parar na Cache: %+v", c)
	}
	mirage := stats.FeedItem{MatchID: "mirage-14-16", At: end.Add(30 * time.Minute), MyScore: 14, TheirScore: 16,
		Players: []stats.FeedPlayer{{ID: fake.ID(1)}}}
	v.Feed = []stats.FeedItem{mirage, cache}
	if c, ok := clipDaPartida(v, mirage); !ok || c.ID != "ot" {
		t.Fatalf("com a Mirage no feed, a jogada é dela: %+v %v", c, ok)
	}
}
