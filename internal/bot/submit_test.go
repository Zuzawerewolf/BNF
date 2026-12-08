package bot

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

func subBot(t *testing.T, ft *fakeTelegram) (*Bot, *subs.Store, *int) {
	t.Helper()
	srv := httptest.NewServer(ft)
	t.Cleanup(srv.Close)
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	st, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	refreshed := 0
	b := &Bot{TG: tg, StatePath: filepath.Join(t.TempDir(), "bot.json"), Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Subs: st, OnSubs: func() { refreshed++ }, username: "BadNewsFursapp"}
	b.Init()
	b.state.Chats[-100] = "grupo"
	v := stats.Build(fake.New(t0).Snapshot(t0), t0)
	v.Clips = []allstar.Clip{{ID: "ok", Title: "Ace na Mirage", SteamID: fake.ID(1), URL: "https://media2.allstar.gg/ok.mp4", Thumb: "https://media2.allstar.gg/ok.jpg", CreatedAt: t0}}
	b.view = v
	return b, st, &refreshed
}

func video() []byte {
	return append(append([]byte{0, 0, 0, 0x18}, []byte("ftypisom")...), bytes.Repeat([]byte{3}, 500)...)
}

func TestSubmitVideoInPrivate(t *testing.T) {
	ft := &fakeTelegram{files: map[string][]byte{"vid1": video()}, members: map[int64]string{7: "member"}}
	b, st, refreshed := subBot(t, ft)
	ctx := context.Background()
	stranger := &Message{MessageID: 1, Chat: Chat{ID: 8, Type: "private"}, From: &User{ID: 8, FirstName: "X"}, Video: &File{FileID: "vid1", FileSize: 503}}
	b.handle(ctx, Update{Message: stranger})
	if len(st.List()) != 0 || !strings.Contains(strings.Join(ft.sentTo(8), " "), "Só quem está no grupo") {
		t.Fatal("quem não está no grupo não pode mandar")
	}

	m := &Message{MessageID: 2, Chat: Chat{ID: 7, Type: "private"}, From: &User{ID: 7, Username: "acey"}, Caption: "Ace de deagle", Video: &File{FileID: "vid1", FileSize: 503}}
	b.handle(ctx, Update{Message: m})
	list := st.List()
	if len(list) != 1 || list[0].Title != "Ace de deagle" || list[0].TGFile != "vid1" || list[0].By != 7 || !list[0].Video() {
		t.Fatalf("clipe guardado: %+v", list)
	}
	if *refreshed != 1 {
		t.Fatalf("o site tinha que refazer uma vez, refez %d", *refreshed)
	}
	got := ft.sentTo(7)
	if len(got) != 1 || !strings.Contains(got[0], "Recebi") || !strings.Contains(got[0], "De quem é a jogada") {
		t.Fatalf("confirmação: %q", got)
	}
	if len(ft.sentTo(-100)) != 0 {
		t.Fatal("clipe mandado à mão não vai sozinho pro grupo")
	}

	// Escolher o dono pelo botão edita a mesma mensagem.
	id := list[0].ID
	conf := &Message{MessageID: 50, Chat: Chat{ID: 7, Type: "private"}}
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "q1", From: &User{ID: 99}, Data: "w:" + id + ":" + fake.ID(2), Message: conf}})
	if c, _ := st.Get(id); c.SteamID != "" {
		t.Fatal("outra pessoa mudou o dono do clipe")
	}
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "q2", From: &User{ID: 7}, Data: "w:" + id + ":" + fake.ID(2), Message: conf}})
	if c, _ := st.Get(id); c.SteamID != fake.ID(2) {
		t.Fatalf("dono não salvo: %+v", c)
	}
	if len(ft.edits) != 1 || ft.edits[0]["_method"] != "editMessageText" || !strings.Contains(ft.edits[0]["text"].(string), "Jogada de") {
		t.Fatalf("a escolha tinha que editar a mensagem: %v", ft.edits)
	}

	// Texto logo depois vira o título.
	b.handle(ctx, Update{Message: &Message{MessageID: 3, Chat: Chat{ID: 7, Type: "private"}, From: &User{ID: 7}, Text: "Ace insano"}})
	if c, _ := st.Get(id); c.Title != "Ace insano" {
		t.Fatalf("título: %q", c.Title)
	}

	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "q3", From: &User{ID: 7}, Data: "x:" + id, Message: conf}})
	if len(st.List()) != 0 {
		t.Fatal("apagar não apagou")
	}
	if strings.Join(ft.toasts, "|") == "" || !strings.Contains(strings.Join(ft.toasts, "|"), "Só quem mandou") {
		t.Fatalf("toasts: %q", ft.toasts)
	}
}

func TestSubmitLinkAndReplyInGroup(t *testing.T) {
	ft := &fakeTelegram{files: map[string][]byte{"vid2": video()}, members: map[int64]string{7: "administrator"}}
	b, st, _ := subBot(t, ft)
	ctx := context.Background()
	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: Chat{ID: 7, Type: "private"}, From: &User{ID: 7}, Text: "clutch 1v3 https://youtu.be/abcDEF12345"}})
	list := st.List()
	if len(list) != 1 || list[0].Link != "https://youtu.be/abcDEF12345" || list[0].Title != "clutch 1v3" {
		t.Fatalf("link: %+v", list)
	}
	b.handle(ctx, Update{Message: &Message{MessageID: 2, Chat: Chat{ID: 7, Type: "private"}, From: &User{ID: 7}, Text: "https://youtu.be/abcDEF12345"}})
	if len(st.List()) != 1 || !strings.Contains(strings.Join(ft.sentTo(7), " "), "já está no site") {
		t.Fatal("link repetido entrou de novo")
	}

	// No grupo: responder o vídeo com /enviar.
	posted := &Message{MessageID: 10, Chat: Chat{ID: -100, Type: "supergroup"}, From: &User{ID: 5}, Video: &File{FileID: "vid2", FileSize: 503}}
	b.handle(ctx, Update{Message: &Message{MessageID: 11, Chat: Chat{ID: -100, Type: "supergroup"}, From: &User{ID: 7}, Text: "/enviar@BadNewsFursapp faca no meio", ReplyTo: posted}})
	list = st.List()
	if len(list) != 2 || list[0].TGFile != "vid2" || list[0].Title != "faca no meio" {
		t.Fatalf("vídeo respondido no grupo: %+v", list)
	}
	if got := ft.sentTo(-100); len(got) != 1 || !strings.Contains(got[0], "Recebi") {
		t.Fatalf("o grupo só recebe a confirmação de quem pediu: %q", got)
	}
}

func TestMandeAPerfeitinha(t *testing.T) {
	ft := &fakeTelegram{members: map[int64]string{7: "member"}}
	b, _, _ := subBot(t, ft)
	ctx := context.Background()
	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: Chat{ID: 7, Type: "private"}, From: &User{ID: 7}, Text: "Mande a Perfeitinha!"}})
	if got := strings.Join(ft.sentTo(7), " "); !strings.Contains(got, "Manda o clipe aqui mesmo") {
		t.Fatalf("a frase não abriu o envio: %q", got)
	}
}

func TestEuSouLinksAndMentions(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	ctx := context.Background()
	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: Chat{ID: 7, Type: "private"}, From: &User{ID: 7}, Text: "/eusou " + b.view.ByID[fake.ID(3)].Name}})
	if got := b.who(b.view, fake.ID(3)); !strings.Contains(got, "tg://user?id=7") {
		t.Fatalf("depois do /eusou a menção tinha que marcar: %s", got)
	}
	b.handle(ctx, Update{Message: &Message{MessageID: 2, Chat: Chat{ID: 8, Type: "private"}, From: &User{ID: 8}, Text: "/eusou " + b.view.ByID[fake.ID(3)].Name}})
	if !strings.Contains(strings.Join(ft.sentTo(8), " "), "outra conta") {
		t.Fatal("dois Telegram no mesmo nick")
	}
	if !b.canSubmit(ctx, &User{ID: 7}, b.view) {
		t.Fatal("quem se ligou pelo /eusou pode mandar clipe")
	}
}

func TestBrowseEditsInPlaceAndInline(t *testing.T) {
	ft := &fakeTelegram{}
	b, st, _ := subBot(t, ft)
	st.Add(subs.Clip{Title: "Wallbang", SteamID: fake.ID(2), TGFile: "vidX", By: 7}, bytes.NewReader(video()), 1<<20, t0.Add(1))
	ctx := context.Background()
	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: Chat{ID: -100, Type: "group"}, Text: "/clips"}})
	ft.mu.Lock()
	first := ft.sent[0]
	ft.mu.Unlock()
	if first["_video"] != true || first["video"] != "vidX" || !strings.Contains(first["text"].(string), "1 de 2") {
		t.Fatalf("/clips começa no mais novo, em vídeo: %v", first)
	}
	msg := &Message{MessageID: 30, Chat: Chat{ID: -100, Type: "group"}, Video: &File{FileID: "vidX"}}
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "q", Data: "n:1:", Message: msg}})
	if len(ft.edits) != 1 || ft.edits[0]["_method"] != "editMessageMedia" {
		t.Fatalf("a seta tinha que editar o vídeo no lugar: %v", ft.edits)
	}
	media := ft.edits[0]["media"].(map[string]any)
	if media["media"] != "https://media2.allstar.gg/ok.mp4" || !strings.Contains(media["caption"].(string), "2 de 2") {
		t.Fatalf("segunda página: %v", media)
	}
	if len(ft.sentTo(-100)) != 1 {
		t.Fatal("navegar não pode mandar mensagem nova")
	}

	b.handle(ctx, Update{InlineQuery: &InlineQuery{ID: "iq", Query: "mirage"}})
	if len(ft.inline) != 1 || ft.inline[0]["video_url"] != "https://media2.allstar.gg/ok.mp4" {
		t.Fatalf("inline: %v", ft.inline)
	}
}
