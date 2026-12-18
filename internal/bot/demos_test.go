package bot

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestConfigurarPedeUmCodigoDeCadaVez(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	codes, err := clipper.Open(filepath.Join(t.TempDir(), "demos.json"))
	if err != nil {
		t.Fatal(err)
	}
	b.Codes = codes
	ctx := context.Background()
	say := func(text string) string {
		before := len(ft.sentTo(7))
		b.handle(ctx, Update{Message: &Message{MessageID: 50, Chat: Chat{ID: 7, Type: "private"}, From: &User{ID: 7}, Text: text}})
		got := ft.sentTo(7)
		if len(got) == before {
			t.Fatalf("%q: sem resposta", text)
		}
		return got[len(got)-1]
	}
	const auth, code = "ABCD-EFGH2-JKLM", "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2"

	if got := say("/configurar"); !strings.Contains(got, "/eusou") {
		t.Fatalf("sem /eusou: %q", got)
	}
	// O /eusou já aponta o próximo passo.
	if got := say("/eusou " + b.view.ByID[fake.ID(3)].Name); !strings.Contains(got, "/configurar") {
		t.Fatalf("/eusou sem o próximo passo: %q", got)
	}
	if got := say("/configurar"); !strings.Contains(got, "código de autenticação") {
		t.Fatalf("começo: %q", got)
	}
	if got := say("oi"); !strings.Contains(got, "Não achei o código") {
		t.Fatalf("texto sem código: %q", got)
	}
	deleted := ft.deleted
	if got := say("  " + auth + " "); !strings.Contains(got, "código da sua partida mais recente") || ft.deleted != deleted+1 || len(codes.List()) != 0 {
		t.Fatalf("auth: %q", got)
	}
	if got := say(code); !strings.Contains(got, "Fechado") || ft.deleted != deleted+2 {
		t.Fatalf("guardar: %q", got)
	}
	if c, ok := codes.Get(fake.ID(3)); !ok || c.Auth != auth || c.Known != code {
		t.Fatalf("código: %+v", c)
	}
	// Acabou o cadastro: texto solto volta para o privado normal.
	if got := say("oi"); strings.Contains(got, "Não achei o código") {
		t.Fatalf("o cadastro não fechou: %q", got)
	}
	// Os dois colados juntos, sem /configurar, também valem.
	codes.Delete(fake.ID(3))
	if got := say("meus códigos: " + code + " e " + auth); !strings.Contains(got, "Fechado") {
		t.Fatalf("juntos: %q", got)
	}
}

func TestFilaEGravar(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	codes, err := clipper.Open(filepath.Join(t.TempDir(), "demos.json"))
	if err != nil {
		t.Fatal(err)
	}
	b.Codes = codes
	b.Board = clipper.OpenBoard(t.TempDir())
	ctx := context.Background()
	say := func(text string) string {
		before := len(ft.sentTo(7))
		b.handle(ctx, Update{Message: &Message{MessageID: 50, Chat: Chat{ID: 7, Type: "private"}, From: &User{ID: 7}, Text: text}})
		got := ft.sentTo(7)
		if len(got) == before {
			t.Fatalf("%q: sem resposta", text)
		}
		return got[len(got)-1]
	}
	const code = "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2"
	say("/eusou " + b.view.ByID[fake.ID(3)].Name)
	me := fake.ID(3)

	if got := say("/gravar"); !strings.Contains(got, "/gravar CSGO-") {
		t.Fatalf("sem código: %q", got)
	}
	if got := say("/gravar " + code); !strings.Contains(got, "Anotei") {
		t.Fatalf("pedido: %q", got)
	}
	if got := say("/fila"); !strings.Contains(got, "pedida") || !strings.Contains(got, "/configurar") {
		t.Fatalf("fila com pedido: %q", got)
	}
	// O gravador pegou: aparece com a posição e o tempo.
	b.Board.SetStatus(clipper.Status{At: time.Now(), AvgSecs: 300, Current: "CSGO-other",
		Queue:   []clipper.QueueJob{{Code: "CSGO-other"}, {Code: code, Steam64: me}},
		History: []clipper.DoneJob{{Code: "CSGO-velha", Steam64: me, At: time.Now(), Clips: 1}}})
	got := say("/fila")
	if !strings.Contains(got, "2ª da fila") || !strings.Contains(got, "uns 8 minutos") || !strings.Contains(got, "1 clipe") || strings.Contains(got, "pedida") {
		t.Fatalf("fila: %q", got)
	}
	// Com o automático ligado, colar um código de partida é pedido.
	codes.Set(me, "ABCD-EFGH2-JKLM", code, 7, time.Now())
	if got := say("CSGO-abcde-fhijk-mnopq-rstuv-wxyz3"); !strings.Contains(got, "Anotei") {
		t.Fatalf("código colado: %q", got)
	}
}
