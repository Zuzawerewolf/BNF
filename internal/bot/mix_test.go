package bot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/store"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

func TestMixFlowInGroup(t *testing.T) {
	ft := &fakeTelegram{members: map[int64]string{}}
	b, _, _ := subBot(t, ft)
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.Mixes = ms
	changed := 0
	b.OnMix = func() { changed++ }
	ctx := context.Background()
	group := Chat{ID: -100, Type: "supergroup"}

	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: group, From: &User{ID: 1, FirstName: "Zuza"}, Text: "/mix hoje 22h mirage"}})
	cur, ok := ms.Active(-100, time.Now().UTC())
	if !ok || cur.Map != "de_mirage" || len(cur.Players) != 1 || cur.Msg == 0 {
		t.Fatalf("mix criado: %+v %v", cur, ok)
	}
	card := ft.sentTo(-100)
	if len(card) != 1 || !strings.Contains(card[0], "Mirage") || !strings.Contains(card[0], "Faltam 9") {
		t.Fatalf("cartão: %q", card)
	}

	msg := &Message{MessageID: cur.Msg, Chat: group}
	for i := 2; i <= 11; i++ {
		b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: fmt.Sprint(i), From: &User{ID: int64(i), FirstName: fmt.Sprintf("P%d", i)}, Data: "m:" + cur.ID + ":in", Message: msg}})
	}
	b.handle(ctx, Update{Message: &Message{MessageID: 2, Chat: group, From: &User{ID: 1}, Text: "/mix add Visitante"}})
	cur, _ = ms.Get(cur.ID)
	if len(cur.Players) != 12 || cur.Players[11].Name != "Visitante" || !cur.Players[11].Guest() {
		t.Fatalf("lista: %+v", cur.Players)
	}

	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "go", From: &User{ID: 5}, Data: "m:" + cur.ID + ":go", Message: &Message{MessageID: cur.Msg, Chat: group}}})
	cur, _ = ms.Get(cur.ID)
	if cur.State != mix.StateClosed || len(cur.Teams) != 2 || len(cur.Bench) != 2 {
		t.Fatalf("sorteio: %s times %d reserva %d", cur.State, len(cur.Teams), len(cur.Bench))
	}
	last := ft.edits[len(ft.edits)-1]["text"].(string)
	if !strings.Contains(last, "Azul") || !strings.Contains(last, "Reserva") {
		t.Fatalf("cartão sorteado: %s", last)
	}

	b.handle(ctx, Update{Message: &Message{MessageID: 3, Chat: group, From: &User{ID: 9}, Text: "/placar 9 13"}})
	cur, _ = ms.Get(cur.ID)
	if cur.State != mix.StateDone || cur.Champion() != 1 || cur.Games[0].ScoreB != 13 {
		t.Fatalf("placar: %+v", cur.Games)
	}
	if changed == 0 {
		t.Fatal("o site não foi avisado")
	}

	// Clipe mandado por quem jogou entra no mix.
	if got := b.clipMix(&User{ID: 3}); got != cur.ID {
		t.Fatalf("clipe de quem jogou: %q", got)
	}
}

func TestMixScoreFromLeetify(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	ms, _ := mix.Open(t.TempDir())
	b.Mixes = ms
	v := b.view
	now := time.Now().UTC()
	m := mix.New("", now.Add(-2*time.Hour))
	m.Chat, m.Msg = -100, 55
	for i := 1; i <= 4; i++ {
		m.Join(mix.Player{Name: fmt.Sprint(i), Steam: fake.ID(i), Rating: float64(i)})
	}
	m.Draw(nil, now.Add(-2*time.Hour))
	ms.Add(m)
	a, bb := v.ByID[m.Teams[0].Players[0].Steam], v.ByID[m.Teams[1].Players[0].Steam]
	at := now.Add(-time.Hour)
	a.Matches = append([]store.PlayerMatch{{ID: "mm", FinishedAt: at, Outcome: "win", MyScore: 13, TheirScore: 4}}, a.Matches...)
	bb.Matches = append([]store.PlayerMatch{{ID: "mm", FinishedAt: at, Outcome: "loss", MyScore: 4, TheirScore: 13}}, bb.Matches...)

	b.checkMixes(context.Background(), v, now)
	got, _ := ms.Get(m.ID)
	if got.State != mix.StateDone || got.Champion() != 0 || !got.Games[0].Auto || got.Games[0].ScoreA != 13 {
		t.Fatalf("placar automático: %+v", got.Games)
	}
	if s := ft.sentTo(-100); len(s) != 1 || !strings.Contains(s[0], "Leetify") {
		t.Fatalf("aviso: %q", s)
	}
}

// editsTo são as edições do Telegram numa mensagem.
func (f *fakeTelegram) editsTo(msg int64) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for _, e := range f.edits {
		if id, _ := e["message_id"].(float64); int64(id) == msg {
			out = append(out, e)
		}
	}
	return out
}

func TestExpireOldLobby(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.Mixes = ms
	changed := 0
	b.OnMix = func() { changed++ }
	ctx := context.Background()
	now := time.Now().UTC()

	old := mix.New("sexta", now.Add(-10*time.Hour))
	old.At = now.Add(-mix.LateGrace - time.Minute)
	old.Chat, old.Msg = -100, 55
	old.Join(mix.Player{Name: "Zuza", Steam: fake.ID(1), TG: 1})
	old.Join(mix.Player{Name: "Visitante"})
	// Dentro da folga: o horário passou faz pouco, o mix pode estar rolando.
	late := mix.New("", now.Add(-6*time.Hour))
	late.At = now.Add(-5 * time.Hour)
	late.Chat, late.Msg = -100, 56
	// Três times com o primeiro jogo anotado: segue em jogo, não expira.
	scored := mix.New("2x2", now.Add(-20*time.Hour))
	for i := 1; i <= 6; i++ {
		scored.Join(mix.Player{Name: fmt.Sprint("P", i), TG: int64(10 + i), Rating: float64(i)})
	}
	scored.Draw(nil, now.Add(-19*time.Hour))
	scored.At = now.Add(-19 * time.Hour)
	if err := scored.Result(0, 0, 13, 9, "", false, now.Add(-18*time.Hour)); err != nil {
		t.Fatal(err)
	}
	scored.Chat, scored.Msg = -100, 57
	for _, m := range []mix.Mix{old, late, scored} {
		if err := ms.Add(m); err != nil {
			t.Fatal(err)
		}
	}

	b.OnView(ctx, b.view, now)
	if _, ok := ms.Get(old.ID); ok {
		t.Fatal("o lobby vencido continua guardado")
	}
	if _, ok := ms.Get(late.ID); !ok {
		t.Fatal("o lobby dentro da folga saiu")
	}
	if got, ok := ms.Get(scored.ID); !ok || got.State != mix.StateClosed {
		t.Fatalf("o mix com placar saiu ou mudou: %+v %v", got.State, ok)
	}
	edits := ft.editsTo(55)
	if len(edits) != 1 {
		t.Fatalf("edições do cartão vencido: %d", len(edits))
	}
	e := edits[0]
	text, _ := e["text"].(string)
	if e["_method"] != "editMessageText" || !strings.Contains(text, "Mix expirado") || !strings.Contains(text, "Zuza, Visitante <i>(convidado)</i>") {
		t.Fatalf("cartão vencido: %v", e)
	}
	if _, ok := e["reply_markup"]; ok {
		t.Fatalf("o cartão vencido ficou com botões: %v", e["reply_markup"])
	}
	if len(ft.editsTo(56)) != 0 || len(ft.editsTo(57)) != 0 {
		t.Fatal("cartão de mix que não venceu foi editado")
	}
	if changed != 1 {
		t.Fatalf("site avisado %d vezes", changed)
	}

	// Na próxima passada não tem mais nada para tirar.
	b.expireMixes(ctx, now.Add(10*time.Minute))
	if changed != 1 || len(ft.editsTo(55)) != 1 {
		t.Fatalf("segunda passada mexeu de novo: %d avisos", changed)
	}
}

func TestExpiredCardText(t *testing.T) {
	at := time.Date(2026, 12, 10, 1, 0, 0, 0, time.UTC) // 22h de 09/12 em Brasília
	m := mix.New("", at.Add(-3*time.Hour))
	m.At = at
	m.Join(mix.Player{Name: "A<b>"})
	got := expiredCard(m)
	if len(got.KB) != 0 {
		t.Fatal("cartão vencido com botões")
	}
	for _, want := range []string{"<b>Mix expirado</b>", "(09/12 às 22:00)", "mais de 6 horas", "Estavam na lista: A&lt;b&gt;", "<code>/mix</code>"} {
		if !strings.Contains(got.Text, want) {
			t.Errorf("faltou %q em %q", want, got.Text)
		}
	}
	bare := expiredCard(mix.New("", at))
	if !strings.Contains(bare.Text, "24 horas aberto") || strings.Contains(bare.Text, "Estavam") {
		t.Errorf("sem horário e sem gente: %q", bare.Text)
	}
}

// expiredLobby é um lobby aberto com horário vencido há d além da folga, com cartão no grupo.
func expiredLobby(now time.Time, d time.Duration, msg int64) mix.Mix {
	m := mix.New("", now.Add(-mix.LateGrace-d-time.Hour))
	m.At = now.Add(-mix.LateGrace - d)
	m.Chat, m.Msg = -100, msg
	return m
}

func expireBot(t *testing.T, ft *fakeTelegram) (*Bot, *mix.Store, *subs.Store) {
	t.Helper()
	b, st, _ := subBot(t, ft)
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.Mixes = ms
	return b, ms, st
}

// Na primeira passada depois do deploy podem vencer muitos de uma vez: só os recentes têm o
// cartão editado, no máximo expireEdits por ciclo, e os velhos saem calados.
func TestExpireBurstIsPaced(t *testing.T) {
	ft := &fakeTelegram{}
	b, ms, _ := expireBot(t, ft)
	ctx := context.Background()
	now := time.Now().UTC()
	var fresh, old []string
	for i := range expireEdits + 3 {
		m := expiredLobby(now, time.Duration(i+1)*time.Minute, int64(100+i))
		fresh = append(fresh, m.ID)
		ms.Add(m)
	}
	for i := range 3 {
		m := expiredLobby(now, expireCardFor+time.Duration(i+1)*time.Hour, int64(200+i))
		old = append(old, m.ID)
		ms.Add(m)
	}

	b.expireMixes(ctx, now)
	if len(ft.edits) != expireEdits {
		t.Fatalf("primeiro ciclo editou %d cartões, queria %d", len(ft.edits), expireEdits)
	}
	for i := range 3 {
		if len(ft.editsTo(int64(200+i))) != 0 {
			t.Fatal("cartão de mix vencido há muito tempo foi editado")
		}
	}
	for _, id := range old {
		if _, ok := ms.Get(id); ok {
			t.Fatal("o mix velho continua no arquivo")
		}
	}
	if left := len(ms.List()); left != 3 {
		t.Fatalf("depois do primeiro ciclo ficaram %d, queria os 3 que esperam o cartão", left)
	}

	b.expireMixes(ctx, now.Add(10*time.Minute))
	if len(ft.edits) != expireEdits+3 || len(ms.List()) != 0 {
		t.Fatalf("segundo ciclo: %d edições, %d mixes", len(ft.edits), len(ms.List()))
	}
	for i := range fresh {
		if len(ft.editsTo(int64(100+i))) != 1 {
			t.Fatalf("cartão %d editado %d vezes", i, len(ft.editsTo(int64(100+i))))
		}
	}
}

// Com 429 o lobby não sai: o cartão continuaria com botões. Tenta de novo no próximo ciclo.
func TestExpireWaitsOnTooManyRequests(t *testing.T) {
	ft := &fakeTelegram{slowDown: true}
	b, ms, _ := expireBot(t, ft)
	ctx := context.Background()
	now := time.Now().UTC()
	a, c := expiredLobby(now, time.Minute, 300), expiredLobby(now, 2*time.Minute, 301)
	ms.Add(a)
	ms.Add(c)

	b.expireMixes(ctx, now)
	if len(ms.List()) != 2 {
		t.Fatal("com 429 o lobby saiu sem o cartão ser editado")
	}
	ft.mu.Lock()
	ft.slowDown = false
	ft.mu.Unlock()
	b.expireMixes(ctx, now.Add(10*time.Minute))
	if len(ms.List()) != 0 || len(ft.editsTo(300)) != 1 || len(ft.editsTo(301)) != 1 {
		t.Fatalf("depois do 429: %d mixes, edições %d e %d", len(ms.List()), len(ft.editsTo(300)), len(ft.editsTo(301)))
	}
}

// Mix com clipe ligado foi jogado: não expira, e o link do clipe para /mix/<id> continua valendo.
func TestExpireKeepsMixWithClip(t *testing.T) {
	ft := &fakeTelegram{}
	b, ms, st := expireBot(t, ft)
	now := time.Now().UTC()
	m := expiredLobby(now, time.Hour, 400)
	ms.Add(m)
	if _, err := st.Add(subs.Clip{Title: "Ace", SteamID: fake.ID(1), Link: "https://youtu.be/abcDEF12345", MixID: m.ID}, nil, 0, now); err != nil {
		t.Fatal(err)
	}
	b.expireMixes(context.Background(), now)
	if _, ok := ms.Get(m.ID); !ok || len(ft.editsTo(400)) != 0 {
		t.Fatal("mix com clipe ligado expirou")
	}
}

// Um clique que gravou logo antes de o lobby vencer não põe o cartão com botões por cima do
// "Mix expirado", e um clique no cartão velho avisa que o mix expirou.
func TestExpireBeatsLateClick(t *testing.T) {
	ft := &fakeTelegram{}
	b, ms, _ := expireBot(t, ft)
	ctx := context.Background()
	now := time.Now().UTC()
	m := expiredLobby(now, time.Minute, 500)
	ms.Add(m)
	stale, err := ms.Update(m.ID, func(x *mix.Mix) error { return x.Join(mix.Player{Name: "Atrasado", TG: 77}) })
	if err != nil {
		t.Fatal(err)
	}

	b.expireMixes(ctx, now)
	b.editMix(ctx, stale) // o handler do clique chegando depois
	edits := ft.editsTo(500)
	if len(edits) != 1 || !strings.Contains(edits[0]["text"].(string), "Mix expirado") {
		t.Fatalf("o cartão vencido foi reescrito: %d edições", len(edits))
	}

	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "x", From: &User{ID: 78, FirstName: "Tardio"}, Data: "m:" + m.ID + ":in",
		Message: &Message{MessageID: 500, Chat: Chat{ID: -100, Type: "supergroup"}}}})
	if got := lastToast(ft); got != "Esse mix expirou." {
		t.Fatalf("toast do clique no mix vencido: %q", got)
	}
	if len(ft.editsTo(500)) != 1 {
		t.Fatal("o clique no mix vencido editou o cartão")
	}
}
