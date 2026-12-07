package bot

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

type cheatRig struct {
	b     *Bot
	ft    *fakeTelegram
	marks *store.Marks
	world *fake.World
}

func newCheatRig(t *testing.T) *cheatRig {
	t.Helper()
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	t.Cleanup(srv.Close)
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	w := fake.New(t0)
	w.Players[fake.ID(1)].Friend.Telegram = "Alfa_TG"
	w.Players[fake.ID(2)].Friend.Telegram = "424242"
	marks, err := store.OpenMarks(filepath.Join(t.TempDir(), "cheaters.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := &cheatRig{ft: ft, marks: marks, world: w}
	build := func() *stats.View {
		s := w.Snapshot(t0)
		s.Cheaters = marks.Snapshot()
		return stats.Build(s, t0)
	}
	r.b = &Bot{TG: tg, Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil)), view: build(), Marks: marks}
	r.b.OnMarks = func() { r.b.SetView(build()) }
	return r
}

func (r *cheatRig) say(chat int64, kind string, from *User, text string) {
	r.b.handle(context.Background(), Update{Message: &Message{MessageID: 1, Chat: Chat{ID: chat, Type: kind}, From: from, Text: text}})
}

func (r *cheatRig) click(chat int64, from *User, data string) {
	r.b.handle(context.Background(), Update{CallbackQuery: &CallbackQuery{ID: "q", From: from, Data: data,
		Message: &Message{MessageID: 2, Chat: Chat{ID: chat, Type: "private"}}}})
}

func (r *cheatRig) last(chat int64) string {
	got := r.ft.sentTo(chat)
	if len(got) == 0 {
		return ""
	}
	return got[len(got)-1]
}

func TestCheaterMarkAndUnmark(t *testing.T) {
	r := newCheatRig(t)
	friend := &User{ID: 7, Username: "alfa_tg"} // o @ não diferencia maiúsculas
	before := r.b.view.ByID[fake.ID(1)]
	nBefore := len(before.Matches)

	r.say(42, "private", friend, "/start cheat_duo-0")
	if got := r.last(42); !strings.Contains(got, "Mirage") || !strings.Contains(got, "Marcar como") {
		t.Fatalf("faltou o pedido de confirmação com a partida: %q", got)
	}
	if r.marks.Has("duo-0") {
		t.Fatal("só pedir não pode marcar")
	}
	r.click(42, friend, "mk:duo-0")
	if !r.marks.Has("duo-0") {
		t.Fatal("a marca não foi gravada")
	}
	if got := r.last(42); !strings.Contains(got, "Marcada") {
		t.Fatalf("faltou a confirmação: %q", got)
	}
	p := r.b.view.ByID[fake.ID(1)]
	if len(p.Matches) != nBefore-1 || len(p.Excluded) != 1 {
		t.Fatalf("a partida marcada tinha que sair da conta: matches=%d (antes %d) excluded=%d", len(p.Matches), nBefore, len(p.Excluded))
	}
	if by := r.marks.Snapshot()["duo-0"].By; by != "Alfa" {
		t.Fatalf("quem marcou: %q", by)
	}

	r.say(42, "private", friend, "/start cheat_duo-0")
	if got := r.last(42); !strings.Contains(got, "Desmarcar") && !strings.Contains(got, "desmarcar") {
		t.Fatalf("partida marcada tinha que oferecer desmarcar: %q", got)
	}
	r.say(42, "private", friend, "/cheater")
	if got := r.last(42); !strings.Contains(got, "duo-0") && !strings.Contains(got, "Mirage") {
		t.Fatalf("/cheater tinha que listar a partida marcada: %q", got)
	}
	r.click(42, friend, "um:duo-0")
	if r.marks.Has("duo-0") {
		t.Fatal("a marca não foi removida")
	}
	if p := r.b.view.ByID[fake.ID(1)]; len(p.Matches) != nBefore || len(p.Excluded) != 0 {
		t.Fatalf("a partida desmarcada tinha que voltar: %d/%d", len(p.Matches), len(p.Excluded))
	}
}

func TestCheaterIDByNumber(t *testing.T) {
	r := newCheatRig(t)
	r.say(43, "private", &User{ID: 424242}, "/start cheat_duo-1")
	r.click(43, &User{ID: 424242}, "mk:duo-1")
	if !r.marks.Has("duo-1") {
		t.Fatal("quem tem o id numérico no friends.json também marca")
	}
}

// Quem se ligou pelo /eusou também marca, sem precisar do campo telegram no friends.json.
// Convidado não marca, nem ligado.
func TestCheaterEuSouLink(t *testing.T) {
	r := newCheatRig(t)
	linked := &User{ID: 77, Username: "sem_friends"}
	r.say(44, "private", linked, "/start cheat_duo-0")
	if got := r.last(44); !strings.Contains(got, "/eusou") {
		t.Fatalf("a recusa devia sugerir o /eusou: %q", got)
	}
	r.b.state = NewState()
	r.b.state.Links["77"] = fake.ID(3)
	r.click(44, linked, "mk:duo-0")
	if !r.marks.Has("duo-0") {
		t.Fatal("quem se ligou pelo /eusou tinha que poder marcar")
	}
	if by := r.marks.Snapshot()["duo-0"].By; by != r.b.view.ByID[fake.ID(3)].Name {
		t.Fatalf("quem marcou: %q", by)
	}
	r.b.view.ByID[fake.ID(4)].Guest = true
	r.b.state.Links["78"] = fake.ID(4)
	r.click(45, &User{ID: 78}, "mk:duo-1")
	if r.marks.Has("duo-1") {
		t.Fatal("convidado ligado pelo /eusou não pode marcar")
	}
}

func TestCheaterRefusesOutsiders(t *testing.T) {
	r := newCheatRig(t)
	stranger := &User{ID: 9, Username: "intruso"}
	r.say(50, "private", stranger, "/start cheat_duo-0")
	if got := r.last(50); !strings.Contains(got, "da matilha") {
		t.Fatalf("quem não é da matilha tem que levar recusa: %q", got)
	}
	// Clicar em um botão antigo ou forjado também não vale.
	r.click(50, stranger, "mk:duo-0")
	if r.marks.Has("duo-0") {
		t.Fatal("quem não é da matilha não pode marcar")
	}
	r.say(50, "private", nil, "/start cheat_duo-0")
	r.say(50, "private", stranger, "/cheater")
	if r.marks.Has("duo-0") {
		t.Fatal("sem remetente conhecido, nada marca")
	}
	// Alguém da matilha só consegue por mensagem privada: no grupo a bot não responde.
	friend := &User{ID: 7, Username: "alfa_tg"}
	r.say(-100, "supergroup", friend, "/start cheat_duo-0")
	if n := len(r.ft.sentTo(-100)); n != 0 {
		t.Fatalf("o grupo recebeu %d mensagens", n)
	}
	// Sem a marcação ligada, a bot nem responde.
	r.b.Marks = nil
	r.say(7, "private", friend, "/start cheat_duo-0")
	if n := len(r.ft.sentTo(7)); n != 0 {
		t.Fatalf("sem Marks a bot não deveria responder, mandou %d", n)
	}
}

func TestCheaterRejectsBadIDs(t *testing.T) {
	r := newCheatRig(t)
	friend := &User{ID: 7, Username: "alfa_tg"}
	for _, id := range []string{"../etc", "a b", "<b>x</b>", strings.Repeat("a", 80), "ab"} {
		r.say(42, "private", friend, "/start cheat_"+id)
		r.click(42, friend, "mk:"+id)
	}
	if n := len(r.marks.Snapshot()); n != 0 {
		t.Fatalf("id inválido virou marca: %v", r.marks.Snapshot())
	}
	r.say(42, "private", friend, "/start cheat_nao-existe")
	if got := r.last(42); !strings.Contains(got, "Não achei") {
		t.Fatalf("partida desconhecida: %q", got)
	}
	r.click(42, friend, "mk:nao-existe")
	if r.marks.Has("nao-existe") {
		t.Fatal("partida que não está no histórico não pode ser marcada")
	}
}

func TestCheaterRateLimit(t *testing.T) {
	r := newCheatRig(t)
	friend := &User{ID: 7, Username: "alfa_tg"}
	for i := 0; i < markBurst+3; i++ {
		r.click(42, friend, "um:nada-"+strings.Repeat("x", 3))
	}
	if got := r.last(42); !strings.Contains(got, "Muita marcação") {
		t.Fatalf("esperava o limite, veio %q", got)
	}
}
