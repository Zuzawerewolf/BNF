package bot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// vetoBot sobe a bot com um mix 2x2 aberto (sem mapa) e quatro pessoas na lista.
func vetoBot(t *testing.T, cmd string) (*Bot, *fakeTelegram, *mix.Store, mix.Mix) {
	t.Helper()
	ft := &fakeTelegram{members: map[int64]string{}}
	b, _, _ := subBot(t, ft)
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.Mixes = ms
	ctx := context.Background()
	group := Chat{ID: -100, Type: "supergroup"}
	b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: group, From: &User{ID: 1, FirstName: "Zuza"}, Text: cmd}})
	cur, ok := ms.Active(-100, time.Now().UTC())
	if !ok {
		t.Fatal("mix não abriu")
	}
	for i := 2; i <= 4; i++ {
		click(b, cur, int64(i), "in")
	}
	return b, ft, ms, cur
}

func click(b *Bot, m mix.Mix, from int64, data string) {
	b.handle(context.Background(), Update{CallbackQuery: &CallbackQuery{ID: fmt.Sprint(from, data), From: &User{ID: from, FirstName: fmt.Sprintf("P<%d>", from)},
		Data: "m:" + m.ID + ":" + data, Message: &Message{MessageID: m.Msg, Chat: Chat{ID: -100, Type: "supergroup"}}}})
}

func lastToast(ft *fakeTelegram) string {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if len(ft.toasts) == 0 {
		return ""
	}
	return ft.toasts[len(ft.toasts)-1]
}

func lastEdit(ft *fakeTelegram) (string, Keyboard) {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	e := ft.edits[len(ft.edits)-1]
	var kb Keyboard
	if rm, ok := e["reply_markup"].(map[string]any); ok {
		for _, row := range rm["inline_keyboard"].([]any) {
			var r []Button
			for _, x := range row.([]any) {
				bm := x.(map[string]any)
				d, _ := bm["callback_data"].(string)
				r = append(r, Button{Text: bm["text"].(string), Data: d})
			}
			kb = append(kb, r)
		}
	}
	return e["text"].(string), kb
}

func TestMixVetoButtons(t *testing.T) {
	b, ft, ms, cur := vetoBot(t, "/mix hoje 22h")
	open := ft.sentTo(-100)
	if c := open[len(open)-1]; !strings.Contains(c, "<pre>") || !strings.Contains(c, "LADO A") || !strings.Contains(c, "os capitães vetam") {
		t.Fatalf("cartão aberto: %s", c)
	}
	click(b, cur, 3, "go")
	cur, _ = ms.Get(cur.ID)
	if cur.Veto == nil || !cur.Vetoing() {
		t.Fatalf("o veto não começou: %+v", cur.Veto)
	}
	text, kb := lastEdit(ft)
	if !strings.Contains(text, "Veto de mapas") || !strings.Contains(text, "Vez do") {
		t.Fatalf("cartão do veto: %s", text)
	}
	if len(vetoButtons(kb)) != len(mix.VetoPool) {
		t.Fatalf("um botão por mapa: %v", kb)
	}
	for _, row := range kb {
		for _, bt := range row {
			if len(bt.Data) > 64 {
				t.Fatalf("callback_data passou de 64 bytes: %q", bt.Data)
			}
			if strings.Contains(bt.Text, "ganhou") {
				t.Fatal("botão de placar no meio do veto")
			}
		}
	}

	turn := cur.Veto.Turn()
	other := cur.Teams[1-turn].Players[0].TG
	edits := len(ft.edits)
	click(b, cur, other, vetoButtons(kb)[0].Data[len("m:"+cur.ID+":"):])
	if got, _ := ms.Get(cur.ID); len(got.Veto.Bans) != 0 {
		t.Fatal("o outro capitão baniu fora da vez")
	}
	if tt := lastToast(ft); !strings.Contains(tt, "vez do "+cur.Teams[turn].Name) {
		t.Fatalf("aviso fora de turno: %q", tt)
	}
	if len(ft.edits) != edits {
		t.Fatal("clique recusado editou o cartão")
	}
	click(b, cur, cur.Teams[turn].Players[1].TG, vetoButtons(kb)[0].Data[len("m:"+cur.ID+":"):])
	if tt := lastToast(ft); !strings.Contains(tt, "capitão") {
		t.Fatalf("aviso de quem não é capitão: %q", tt)
	}

	// Os capitães banem alternando até sobrar um.
	for range len(mix.VetoPool) - 1 {
		cur, _ = ms.Get(cur.ID)
		_, kb = lastEdit(ft)
		btn := vetoButtons(kb)[0]
		click(b, cur, cur.Teams[cur.Veto.Turn()].Players[0].TG, btn.Data[len("m:"+cur.ID+":"):])
		// Um toque repetido no mesmo botão (mesmo número de ban) não bane de novo.
		click(b, cur, cur.Teams[cur.Veto.Turn()].Players[0].TG, btn.Data[len("m:"+cur.ID+":"):])
	}
	cur, _ = ms.Get(cur.ID)
	if !cur.Veto.Done() || cur.Map != "de_train" || len(cur.Veto.Bans) != len(mix.VetoPool)-1 {
		t.Fatalf("fim do veto: %q %+v", cur.Map, cur.Veto.Bans)
	}
	text, kb = lastEdit(ft)
	if !strings.Contains(text, "<b>Mapa: Train</b>") || !strings.Contains(text, "<s>Ancient</s>") || len(vetoButtons(kb)) != 0 {
		t.Fatalf("cartão depois do veto: %s %v", text, kb)
	}
	if !strings.Contains(text, "ganhou") && !hasText(kb, "ganhou") {
		t.Fatal("sem botão de placar depois do veto")
	}
	if cur.Msg == 0 || len(ft.sentTo(-100)) != len(open) {
		t.Fatal("o veto mandou mensagem nova em vez de editar o cartão")
	}
}

func TestMixVetoOnFixedMap(t *testing.T) {
	b, ft, ms, cur := vetoBot(t, "/mix 2x2 mirage")
	click(b, cur, 2, "go")
	cur, _ = ms.Get(cur.ID)
	if cur.Veto != nil || cur.Map != "de_mirage" {
		t.Fatal("mapa marcado não tem veto sozinho")
	}
	_, kb := lastEdit(ft)
	if !hasText(kb, "Vetar mapas") {
		t.Fatalf("sem botão de pedir veto: %v", kb)
	}
	click(b, cur, 3, "veto")
	if cur, _ = ms.Get(cur.ID); cur.Veto != nil || !strings.Contains(lastToast(ft), "quem marcou") {
		t.Fatalf("qualquer um pediu o veto: %q", lastToast(ft))
	}
	click(b, cur, 1, "veto")
	if cur, _ = ms.Get(cur.ID); cur.Veto == nil || cur.Map != "" {
		t.Fatal("quem marcou não conseguiu pedir o veto")
	}
	// Depois do sorteio, só quem marcou (ou admin) refaz os times.
	click(b, cur, 2, "open")
	click(b, cur, 2, "go")
	if cur, _ = ms.Get(cur.ID); cur.Veto == nil || !strings.Contains(lastToast(ft), "quem marcou") {
		t.Fatalf("qualquer um zerou o veto: %q", lastToast(ft))
	}
	b.Admins = map[int64]bool{9: true}
	click(b, cur, 9, "go")
	if cur, _ = ms.Get(cur.ID); cur.Veto != nil || cur.Map != "de_mirage" {
		t.Fatal("admin não sorteou de novo")
	}
	click(b, cur, 1, "veto")
	// Voltar pra lista devolve o mapa marcado.
	click(b, cur, 1, "open")
	if cur, _ = ms.Get(cur.ID); cur.Veto != nil || cur.Map != "de_mirage" {
		t.Fatalf("voltar pra lista: %+v %q", cur.Veto, cur.Map)
	}
}

func TestMixCardEscapesAndFits(t *testing.T) {
	b, _, _ := subBot(t, &fakeTelegram{})
	m := mix.New(strings.Repeat("<b>t</b>", 20)+" 5x5", time.Now().UTC())
	for i := range mix.MaxPlayers {
		m.Join(mix.Player{Name: fmt.Sprintf("<a href=x>%02d 😈😈😈😈😈😈😈😈😈😈😈😈😈😈😈😈😈😈😈😈😈😈😈😈", i), TG: int64(i + 1)})
	}
	check := func(o Out) {
		t.Helper()
		if strings.Contains(o.Text, "<a href=x>") {
			t.Fatalf("nome sem escapar: %s", o.Text)
		}
		if n := utf8.RuneCountInString(o.Text); n > 4096 {
			t.Fatalf("cartão com %d caracteres", n)
		}
		for _, row := range o.KB {
			for _, bt := range row {
				if len(bt.Data) > 64 {
					t.Fatalf("callback_data com %d bytes", len(bt.Data))
				}
			}
		}
	}
	check(b.mixCard(m, 0))
	m.Draw(nil, time.Now().UTC())
	check(b.mixCard(m, 3))
	n := m
	n.Players = n.Players[:10]
	n.State, n.Teams, n.Bench, n.Games = mix.StateOpen, nil, nil, nil
	n.Veto = nil
	n.Draw(nil, time.Now().UTC())
	for !n.Veto.Done() {
		n.BanMap(n.Teams[n.Veto.Turn()].Players[0].TG, "", n.Veto.Left()[0], false)
		check(b.mixCard(n, 0))
	}
	n.Result(0, 0, 13, 11, "", false, time.Now().UTC())
	check(b.mixCard(n, 2))
}

func TestPlainKeepsColumns(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Lelute 🔜 Bed", "Lelute Bed"},
		{"😈", "?"},
		{"Muito Comprido Demais", "Muito Comprid…"},
		{"José", "José"},
	} {
		if got := plain(c.in, 14); got != c.want || cols(got) > 14 {
			t.Errorf("plain(%q) = %q, queria %q", c.in, got, c.want)
		}
	}
}

func vetoButtons(kb Keyboard) []Button {
	var out []Button
	for _, row := range kb {
		for _, bt := range row {
			if strings.Contains(bt.Data, ":b:") {
				out = append(out, bt)
			}
		}
	}
	return out
}

func hasText(kb Keyboard, s string) bool {
	for _, row := range kb {
		for _, bt := range row {
			if strings.Contains(bt.Text, s) {
				return true
			}
		}
	}
	return false
}

func TestMixVoteIgnoredWithVeto(t *testing.T) {
	b, ft, ms, cur := vetoBot(t, "/mix hoje 22h")
	click(b, cur, 2, "v:de_mirage")
	if cur, _ = ms.Get(cur.ID); len(cur.Votes) != 0 || !strings.Contains(lastToast(ft), "veto") {
		t.Fatalf("voto num mix de dois times: %v %q", cur.Votes, lastToast(ft))
	}
	if hasText(b.mixCard(cur, 0).KB, "Mirage") {
		t.Fatal("botão de voto num mix de dois times")
	}
	w, _, wms, wcur := vetoBot(t, "/mix 2x2")
	click(w, wcur, 2, "v:de_mirage")
	if wcur, _ = wms.Get(wcur.ID); len(wcur.Votes) != 1 {
		t.Fatal("2x2 perdeu a votação")
	}
}

func TestMixDraftPickIsStepBound(t *testing.T) {
	b, ft, ms, cur := vetoBot(t, "/mix hoje 22h")
	for i := 5; i <= 6; i++ {
		click(b, cur, int64(i), "in")
	}
	click(b, cur, 1, "draft")
	cur, _ = ms.Get(cur.ID)
	_, kb := lastEdit(ft)
	var picks []Button
	for _, row := range kb {
		for _, bt := range row {
			if strings.Contains(bt.Data, ":pk:") {
				picks = append(picks, bt)
			}
			if len(bt.Data) > 64 {
				t.Fatalf("callback_data com %d bytes", len(bt.Data))
			}
		}
	}
	if len(picks) != len(cur.Draft.Pool) || !strings.HasPrefix(picks[0].Data, "m:"+cur.ID+":pk:0:") {
		t.Fatalf("botões do draft: %v", picks)
	}
	capt := cur.Teams[cur.Draft.Turn()].Players[0].TG
	click(b, cur, capt, strings.TrimPrefix(picks[0].Data, "m:"+cur.ID+":"))
	cur, _ = ms.Get(cur.ID)
	if cur.Draft == nil || cur.Draft.Picks != 1 {
		t.Fatalf("primeira escolha: %+v", cur.Draft)
	}
	// Botão velho (de antes da primeira escolha) não escolhe a pessoa errada.
	before := len(cur.Draft.Pool)
	capt = cur.Teams[cur.Draft.Turn()].Players[0].TG
	click(b, cur, capt, strings.TrimPrefix(picks[1].Data, "m:"+cur.ID+":"))
	if cur, _ = ms.Get(cur.ID); len(cur.Draft.Pool) != before {
		t.Fatal("clique atrasado escolheu alguém")
	}
}

func TestMixLeetifyDuringVeto(t *testing.T) {
	ft := &fakeTelegram{}
	b, _, _ := subBot(t, ft)
	ms, _ := mix.Open(t.TempDir())
	b.Mixes = ms
	v := b.view
	now := time.Now().UTC()
	m := mix.New("", now.Add(-2*time.Hour))
	m.Chat, m.Msg = -100, 55
	for i := 1; i <= 4; i++ {
		m.Join(mix.Player{Name: fmt.Sprint(i), Steam: fake.ID(i), TG: int64(i), Rating: float64(i)})
	}
	m.Draw(nil, now.Add(-2*time.Hour))
	if !m.Vetoing() {
		t.Fatal("veto não começou")
	}
	ms.Add(m)
	a, bb := v.ByID[m.Teams[0].Players[0].Steam], v.ByID[m.Teams[1].Players[0].Steam]
	at := now.Add(-time.Hour)
	a.Matches = append([]store.PlayerMatch{{ID: "vv", Map: "de_anubis", FinishedAt: at, Outcome: "win", MyScore: 13, TheirScore: 4}}, a.Matches...)
	bb.Matches = append([]store.PlayerMatch{{ID: "vv", Map: "de_anubis", FinishedAt: at, Outcome: "loss", MyScore: 4, TheirScore: 13}}, bb.Matches...)
	b.checkMixes(context.Background(), v, now)
	got, _ := ms.Get(m.ID)
	if got.Map != "de_anubis" || !got.Veto.Cut || got.Vetoing() {
		t.Fatalf("placar no meio do veto: %q %+v", got.Map, got.Veto)
	}
	if text := b.mixCard(got, 0).Text; strings.Contains(text, "Vez do") || !strings.Contains(text, "interrompido") {
		t.Fatalf("cartão depois do placar: %s", text)
	}
}
