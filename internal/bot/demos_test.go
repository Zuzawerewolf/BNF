package bot

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/fake"
)

func TestDemosGuardaEApagaAMensagem(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	codes, err := clipper.Open(filepath.Join(t.TempDir(), "demos.json"))
	if err != nil {
		t.Fatal(err)
	}
	b.Codes = codes
	ctx := context.Background()
	say := func(chat int64, typ string, from int64, text string) string {
		before := len(ft.sentTo(chat))
		b.handle(ctx, Update{Message: &Message{MessageID: 50, Chat: Chat{ID: chat, Type: typ}, From: &User{ID: from}, Text: text}})
		got := ft.sentTo(chat)
		if len(got) == before {
			t.Fatalf("%q: sem resposta", text)
		}
		return got[len(got)-1]
	}
	const auth, code = "ABCD-EFGH2-JKLM", "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2"

	if got := say(7, "private", 7, "/demos "+auth+" "+code); !strings.Contains(got, "/eusou") || len(codes.List()) != 0 {
		t.Fatalf("quem não é da matilha: %q", got)
	}
	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: Chat{ID: 7, Type: "private"}, From: &User{ID: 7}, Text: "/eusou " + b.view.ByID[fake.ID(3)].Name}})

	deleted := ft.deleted
	if got := say(-100, "supergroup", 7, "/demos "+auth+" "+code); !strings.Contains(got, "Apaguei") || ft.deleted != deleted+1 || len(codes.List()) != 0 {
		t.Fatalf("código no grupo: %q", got)
	}
	if got := say(7, "private", 7, "/demos"); !strings.Contains(got, "ainda não mandou") {
		t.Fatalf("sem código: %q", got)
	}
	if got := say(7, "private", 7, "/demos ABCD "+code); !strings.Contains(got, "AAAA-AAAAA-AAAA") {
		t.Fatalf("auth ruim: %q", got)
	}
	// Na ordem trocada também vale.
	deleted = ft.deleted
	if got := say(7, "private", 7, "/demos "+code+" "+auth); !strings.Contains(got, "Fechado") || ft.deleted != deleted+1 {
		t.Fatalf("guardar: %q", got)
	}
	if c, ok := codes.Get(fake.ID(3)); !ok || c.Auth != auth || c.Known != code || c.By != 7 {
		t.Fatalf("código: %+v", c)
	}
	if got := say(7, "private", 7, "/demos"); !strings.Contains(got, "ligado desde") {
		t.Fatalf("status: %q", got)
	}
	codes.MarkBroken(fake.ID(3), "HTTP 403")
	if got := say(7, "private", 7, "/demos"); !strings.Contains(got, "parado") {
		t.Fatalf("status parado: %q", got)
	}
	if got := say(7, "private", 7, "/demos parar"); !strings.Contains(got, "apaguei seus códigos") || len(codes.List()) != 0 {
		t.Fatalf("parar: %q", got)
	}
}
