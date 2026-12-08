package bot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

func TestMixEqualizeButton(t *testing.T) {
	b, ft, ms, cur := vetoBot(t, "/mix hoje 22h")
	// Na lista aberta qualquer um equilibra.
	click(b, cur, 3, "eq")
	got, _ := ms.Get(cur.ID)
	if got.How != mix.HowEven || len(got.Teams) != 2 || got.Veto == nil {
		t.Fatalf("equilibrar não montou os times com veto: %+v", got)
	}
	text, kb := lastEdit(ft)
	if !strings.Contains(text, "Times equilibrados pela Nota do Grupo · diferença de ") || !strings.Contains(text, "mediana da matilha") {
		t.Fatalf("faltou a linha do equilíbrio: %s", text)
	}
	if !hasButton(kb, "Equilibrar times") {
		t.Fatalf("depois dos times o botão continua: %v", kb)
	}
	// Depois dos times, só quem marcou ou admin.
	click(b, cur, 3, "eq")
	if tt := lastToast(ft); !strings.Contains(tt, "Só quem marcou") {
		t.Fatalf("aviso: %q", tt)
	}
	// Quem marcou passa da permissão; como os times não mudariam, nada mexe.
	edits := len(ft.edits)
	click(b, cur, 1, "eq")
	if tt := lastToast(ft); tt != "Os times já estão equilibrados." || len(ft.edits) != edits {
		t.Fatalf("equilibrar de novo: %q, %d edições", tt, len(ft.edits)-edits)
	}
}

func hasButton(kb Keyboard, text string) bool {
	for _, row := range kb {
		for _, bt := range row {
			if bt.Text == text {
				return true
			}
		}
	}
	return false
}

// hourView monta uma matilha que joga sempre no mesmo dia e hora, daqui a 3 horas
// na semana, nas últimas 4 semanas.
func hourView(n int, now time.Time) *stats.View {
	at := now.In(brt).Add(3 * time.Hour).Truncate(time.Hour).Add(10 * time.Minute)
	v := &stats.View{ByID: map[string]*stats.Player{}}
	for i := range n {
		p := &stats.Player{ID: fmt.Sprintf("s%d", i), Name: fmt.Sprintf("Lobo<%d>", i)}
		for w := 1; w <= 4; w++ {
			start := at.AddDate(0, 0, -7*w)
			p.Matches = append(p.Matches, store.PlayerMatch{FinishedAt: start.Add(40 * time.Minute)})
		}
		v.Players = append(v.Players, p)
		v.ByID[p.ID] = p
	}
	return v
}

func TestMixHourText(t *testing.T) {
	b, _, ms, cur := vetoBot(t, "/mix hoje 22h")
	now := time.Now().UTC()
	ms.Update(cur.ID, func(x *mix.Mix) error { return x.Join(mix.Player{Name: "Lobo<0>", Steam: "s0"}) })

	text := b.hourText(hourView(40, now), -100, now)
	if !strings.Contains(text, "Estimativa nossa") || !strings.Contains(text, "Lobo&lt;1&gt;") || strings.Contains(text, "Lobo<1>") {
		t.Fatalf("texto sem aviso ou sem escape: %s", text)
	}
	if !strings.Contains(text, "<b>Lobo&lt;0&gt; 100%</b>") || !strings.Contains(text, "e mais 28") || !strings.Contains(text, "fecha o 5x5") {
		t.Fatalf("faltou destaque da lista, corte de nomes ou o 5x5: %s", text)
	}
	if utf8.RuneCountInString(text) > 4096 {
		t.Fatalf("passou do limite: %d", utf8.RuneCountInString(text))
	}
	if few := b.hourText(hourView(3, now), -100, now); !strings.Contains(few, "faltam 7 pro 5x5") {
		t.Fatalf("com 3 tinha que dizer quantos faltam: %s", few)
	}
	if empty := b.hourText(&stats.View{}, -100, now); !strings.Contains(empty, "Ainda não tem partida") {
		t.Fatalf("sem dados: %s", empty)
	}
}

func TestMixHourButtonAndCommand(t *testing.T) {
	b, ft, _, cur := vetoBot(t, "/mix hoje 22h")
	open := ft.sentTo(-100)
	ft.mu.Lock()
	cardKB := fmt.Sprint(ft.sent[len(ft.sent)-1]["reply_markup"])
	ft.mu.Unlock()
	if !strings.Contains(cardKB, "m:"+cur.ID+":hr") {
		t.Fatalf("cartão aberto sem Sugerir horário: %s", cardKB)
	}
	before := len(open)
	click(b, cur, 2, "hr")
	click(b, cur, 3, "hr")
	if n := len(ft.sentTo(-100)) - before; n != 1 {
		t.Fatalf("dois cliques seguidos mandaram %d respostas", n)
	}
	if tt := lastToast(ft); !strings.Contains(tt, "Acabei de mandar") {
		t.Fatalf("segundo clique: %q", tt)
	}
	ctx := context.Background()
	group := Chat{ID: -100, Type: "supergroup"}
	// O comando no grupo passa pela mesma trava do botão.
	b.handle(ctx, Update{Message: &Message{MessageID: 9, Chat: group, From: &User{ID: 5, FirstName: "Kiwa"}, Text: "/mix horario"}})
	all := ft.sentTo(-100)
	if last := all[len(all)-1]; !strings.Contains(last, "há pouco") || strings.Contains(last, "Sugerir horário pro Mix") {
		t.Fatalf("/mix horario logo depois do botão: %s", last)
	}
	// No privado não tem trava.
	dm := Chat{ID: 5, Type: "private"}
	for i := range 2 {
		b.handle(ctx, Update{Message: &Message{MessageID: int64(20 + i), Chat: dm, From: &User{ID: 5, FirstName: "Kiwa"}, Text: "/mix horario"}})
	}
	if got := ft.sentTo(5); len(got) != 2 || !strings.Contains(got[1], "Sugerir horário pro Mix") {
		t.Fatalf("no privado: %v", got)
	}
}

func TestMixHourFailedSendDoesNotLock(t *testing.T) {
	b, ft, _, cur := vetoBot(t, "/mix hoje 22h")
	ft.mu.Lock()
	ft.block = -100
	ft.mu.Unlock()
	click(b, cur, 2, "hr")
	if tt := lastToast(ft); !strings.Contains(tt, "Não consegui") {
		t.Fatalf("envio que falhou: %q", tt)
	}
	ft.mu.Lock()
	ft.block = 0
	ft.mu.Unlock()
	click(b, cur, 2, "hr")
	if tt := lastToast(ft); tt != "Mandei os horários" {
		t.Fatalf("a falha não pode travar o próximo pedido: %q", tt)
	}
}

func TestMixHelpHasHourButton(t *testing.T) {
	var markup string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendPhoto") {
			markup = r.FormValue("reply_markup")
		}
		w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &Bot{TG: tg, Mixes: ms, Log: slog.New(slog.DiscardHandler)}
	b.cmdMix(context.Background(), &Message{MessageID: 1, Chat: Chat{ID: -100, Type: "supergroup"}, From: &User{ID: 1}}, "ajuda", nil)
	if !strings.Contains(markup, `"m:-:hr"`) || !strings.Contains(markup, "Sugerir horário") {
		t.Fatalf("ajuda sem Sugerir horário: %q", markup)
	}
}
