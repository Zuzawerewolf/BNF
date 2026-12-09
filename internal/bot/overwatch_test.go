package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/overwatch"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

func owRig(t *testing.T) (*cheatRig, *overwatch.Store, overwatch.Case) {
	t.Helper()
	r := newCheatRig(t)
	dir := t.TempDir()
	cs, err := overwatch.Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	r.b.StatePath = filepath.Join(dir, "bot.json")
	r.b.Init()
	r.b.state.Chats[-100] = "grupo"
	r.b.Cases = cs
	c, err := cs.Add(overwatch.Case{By: 9, ByName: "@zuza", Suspect: "<i>fulano</i>", Rounds: "7 a 12"},
		bytes.NewReader([]byte("PBDEMS2\x00demo")), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return r, cs, c
}

func (r *cheatRig) clickIn(chat int64, from *User, data string) {
	r.b.handle(context.Background(), Update{CallbackQuery: &CallbackQuery{ID: "q", From: from, Data: data,
		Message: &Message{MessageID: 101, Chat: Chat{ID: chat, Type: "supergroup"}}}})
}

func TestCaseCardGoesToTheGroupOnce(t *testing.T) {
	r, _, c := owRig(t)
	r.b.syncCases(context.Background(), time.Now())
	r.b.syncCases(context.Background(), time.Now())
	got := r.ft.sentTo(-100)
	if len(got) != 1 {
		t.Fatalf("o cartão sai uma vez só: %d", len(got))
	}
	if !strings.Contains(got[0], "&lt;i&gt;fulano&lt;/i&gt;") || !strings.Contains(got[0], "Cheater 0") {
		t.Fatalf("cartão: %s", got[0])
	}
	kb := r.ft.sent[0]["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	for _, b := range append(kb[0].([]any), kb[1].([]any)...) {
		if d, _ := b.(map[string]any)["callback_data"].(string); len(d) > 64 || !strings.Contains(d, ":"+c.ID) {
			t.Fatalf("callback_data %q", d)
		}
	}
}

func TestOnlyThePackVotesAndTheCardCounts(t *testing.T) {
	r, cs, c := owRig(t)
	r.b.syncCases(context.Background(), time.Now())
	r.clickIn(-100, &User{ID: 555, Username: "estranho"}, "ow:"+c.ID+":c")
	if got, _ := cs.Get(c.ID); got.Tally().Total() != 0 || r.ft.toasts[0] != owRefuse {
		t.Fatalf("quem não é da matilha não vota: %v", r.ft.toasts)
	}
	member := &User{ID: 7, Username: "alfa_tg"}
	r.clickIn(-100, member, "ow:"+c.ID+":c")
	r.clickIn(-100, member, "ow:"+c.ID+":c")
	if got, _ := cs.Get(c.ID); got.Tally() != (overwatch.Tally{Cheater: 1}) {
		t.Fatalf("voto da matilha: %+v", got.Tally())
	}
	if len(r.ft.edits) != 1 || !strings.Contains(r.ft.edits[0]["text"].(string), "Cheater 1") {
		t.Fatalf("o cartão atualiza uma vez, o clique repetido não edita: %d", len(r.ft.edits))
	}
	if last := r.ft.toasts[len(r.ft.toasts)-1]; !strings.Contains(last, "já está") {
		t.Fatalf("clique repetido: %q", last)
	}
}

func TestCaseVerdictIsAnnouncedOnce(t *testing.T) {
	r, cs, c := owRig(t)
	r.b.syncCases(context.Background(), time.Now())
	cs.Vote(c.ID, 7, overwatch.Clean, time.Now())
	later := time.Now().Add(overwatch.Window)
	r.b.syncCases(context.Background(), later)
	r.b.syncCases(context.Background(), later)
	got := r.ft.sentTo(-100)
	if len(got) != 2 || !strings.Contains(got[1], "Veredito: <b>Limpo</b> (1 de 1 votos)") {
		t.Fatalf("anúncio: %q", got)
	}
	last := r.ft.edits[len(r.ft.edits)-1]
	if kb := last["reply_markup"].(map[string]any)["inline_keyboard"].([]any); len(kb) != 1 || !strings.Contains(last["text"].(string), "Veredito: <b>Limpo</b>") {
		t.Fatalf("o cartão fechado mostra o veredito e só o botão do site: %v", last)
	}
	if done, _ := cs.Get(c.ID); done.File != "" || !done.Announced {
		t.Fatalf("caso fechado: %+v", done)
	}
}

// flakyGroup derruba o primeiro envio para um chat e repassa o resto ao Telegram falso.
type flakyGroup struct {
	next http.Handler
	chat int64
	mu   sync.Mutex
	hit  bool
}

func (f *flakyGroup) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	json.Unmarshal(raw, &body)
	f.mu.Lock()
	fail := strings.HasSuffix(r.URL.Path, "/sendMessage") && body["chat_id"] == float64(f.chat) && !f.hit
	if fail {
		f.hit = true
	}
	f.mu.Unlock()
	if fail {
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 500, "description": "Internal Server Error"})
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	f.next.ServeHTTP(w, r)
}

func TestCaseCardRetriesOnlyTheGroupThatFailed(t *testing.T) {
	r, cs, c := owRig(t)
	r.b.state.Chats[-200] = "outro grupo"
	srv := httptest.NewServer(&flakyGroup{next: r.ft, chat: -200})
	t.Cleanup(srv.Close)
	r.b.TG.BaseURL = srv.URL
	r.b.syncCases(context.Background(), time.Now())
	if got, _ := cs.Get(c.ID); len(got.Msgs) != 1 || got.Msgs[-100] == 0 {
		t.Fatalf("o grupo que deu certo fica guardado na hora: %v", got.Msgs)
	}
	r.b.syncCases(context.Background(), time.Now())
	r.b.syncCases(context.Background(), time.Now())
	if len(r.ft.sentTo(-100)) != 1 || len(r.ft.sentTo(-200)) != 1 {
		t.Fatalf("cada grupo ganha um cartão: %d e %d", len(r.ft.sentTo(-100)), len(r.ft.sentTo(-200)))
	}
	if got, _ := cs.Get(c.ID); len(got.Msgs) != 2 {
		t.Fatalf("os dois cartões guardados: %v", got.Msgs)
	}
}

func TestDemoLinkGoesToThePrivateChat(t *testing.T) {
	r, cs, c := owRig(t)
	st, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.b.Subs = st
	r.clickIn(-100, &User{ID: 555, Username: "estranho"}, "od:"+c.ID)
	if len(r.ft.sentTo(555)) != 0 || r.ft.toasts[len(r.ft.toasts)-1] != owRefuse {
		t.Fatal("quem não é da matilha não recebe a demo")
	}
	r.clickIn(-100, &User{ID: 7, Username: "alfa_tg"}, "od:"+c.ID)
	if len(r.ft.sentTo(7)) != 1 || !strings.Contains(r.ft.toasts[len(r.ft.toasts)-1], "privado") {
		t.Fatalf("o link vai para o privado: %v", r.ft.toasts)
	}
	kb := r.ft.sent[len(r.ft.sent)-1]["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	link := kb[0].([]any)[0].(map[string]any)["url"].(string)
	raw, _ := strings.CutPrefix(link, "https://x/overwatch/"+c.ID+"/demo?t=")
	tok, _ := url.QueryUnescape(raw)
	if pass, ok := st.VerifyFor(overwatch.DemoPass, tok, time.Now()); !ok || pass.Name != c.ID || pass.User != 7 ||
		pass.Exp.After(time.Now().Add(overwatch.DemoTTL+time.Minute)) {
		t.Fatalf("link pessoal, do caso e curto: %s", link)
	}
	// Quem nunca abriu o privado da bot é avisado para abrir.
	r.ft.block = 424242
	r.clickIn(-100, &User{ID: 424242}, "od:"+c.ID)
	if !strings.Contains(r.ft.toasts[len(r.ft.toasts)-1], "Abre o privado") {
		t.Fatalf("aviso para abrir o privado: %v", r.ft.toasts)
	}
	cs.Sweep(time.Now().Add(overwatch.Window))
	r.clickIn(-100, &User{ID: 7, Username: "alfa_tg"}, "od:"+c.ID)
	if len(r.ft.sentTo(7)) != 1 {
		t.Fatal("caso fechado não manda link")
	}
}

func TestOverwatchLinkIsForThePack(t *testing.T) {
	r, _, _ := owRig(t)
	st, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.b.Subs = st
	r.say(5, "private", &User{ID: 5, Username: "estranho"}, "/overwatch")
	if r.last(5) != owRefuse {
		t.Fatalf("quem não é da matilha não ganha link: %q", r.last(5))
	}
	r.say(7, "private", &User{ID: 7, Username: "alfa_tg"}, "/start overwatch")
	kb := r.ft.sent[len(r.ft.sent)-1]["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	link := kb[0].([]any)[0].(map[string]any)["url"].(string)
	tok, _ := strings.CutPrefix(link, "https://x/overwatch/enviar?t=")
	if tok == link {
		t.Fatalf("link: %s", link)
	}
	if _, ok := st.Verify(tok, time.Now()); ok {
		t.Fatal("o link do Overwatch não abre o formulário de clipe")
	}
	pass, ok := st.VerifyFor("overwatch", tok, time.Now())
	if want := r.b.currentView().ByID[fake.ID(1)].Name; !ok || pass.Name != want {
		t.Fatalf("o link leva o nome na matilha (%q), não o @: %q", want, pass.Name)
	}
}
