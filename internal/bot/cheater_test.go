package bot

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/party"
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

func cheatF(v float64) *float64 { return &v }

// Regra: a partida que a detecção automática tirou da conta ainda é avisada no grupo, mas o aviso
// é só o nome de todos os pegos (escapado) e a frase "Essa partida não valeu, bora de novo!".
// Nada de placar, mapa, destaques, motivo, número, foto, link, botão ou vídeo. Quem é da matilha
// nunca é citado.
func TestPartyAvisaCheaterAutomatico(t *testing.T) {
	w := fake.New(t0)
	s := NewState()
	Diff(stats.Build(w.Snapshot(t0), t0), s, t0, "https://x")
	t1 := t0.Add(10 * time.Minute)
	w.AddGame(t1, fake.Game{ID: "trio-cheat", Map: "de_ancient", Source: "matchmaking", Ago: 2 * time.Minute,
		Mine: 7, Them: 13, Team: []int{1, 2, 3}, Kills: map[int]int{1: 10, 2: 11, 3: 9}})
	snap := w.Snapshot(t1)
	snap.Boards = map[string]store.MatchBoard{"trio-cheat": {ID: "trio-cheat", Players: []store.BoardPlayer{
		{ID: fake.ID(1), Name: "a", Team: 2, Rounds: 20, Preaim: cheatF(2)},
		{ID: "76561198000000999", Name: "<b>Hacker</b>", Team: 3, Rounds: 20, Preaim: cheatF(3.1), AimRead: true},
		{ID: "76561198000000998", Name: "Mirador", Team: 3, Rounds: 20, Preaim: cheatF(9), AimFlag: true, AimRead: true},
	}}}
	snap.OppAim = map[string]store.OppAim{"76561198000000998": {Aim: cheatF(98), At: t1}}
	v := stats.Build(snap, t1)
	if len(v.Feed) > 0 && v.Feed[0].MatchID == "trio-cheat" {
		t.Fatal("a partida com cheater não pode ficar no feed da conta")
	}
	var ev Event
	for _, e := range DiffCom(v, s, t1, "https://x", party.Config{Min: 3, Destaques: true}) {
		if strings.HasPrefix(e.Key, "party:trio-cheat:") {
			ev = e
		}
	}
	want := "Cheaters: <b>&lt;b&gt;Hacker&lt;/b&gt;</b>, <b>Mirador</b>\nEssa partida não valeu, bora de novo!"
	if ev.Text != want {
		t.Fatalf("aviso de cheater:\n%q\nqueria\n%q", ev.Text, want)
	}
	if !ev.Bare || ev.Photo != "" || ev.URL != "" || ev.Video != "" {
		t.Fatalf("o aviso de cheater vai só com o texto: %+v", ev)
	}
	// O mesmo texto pelo partyText, que o /postar também usa.
	if got := partyText(v, stats.FeedItem{MatchID: "trio-cheat", Map: "de_ancient", MyScore: 7, TheirScore: 13,
		Players: []stats.FeedPlayer{{ID: fake.ID(1)}}}, "https://x", true); got != want {
		t.Fatalf("partyText = %q, queria %q", got, want)
	}

	// Um pego só: "Cheater", no singular.
	one := &stats.MatchInfo{Auto: []stats.Suspect{{ID: "1", Name: "Fulano", Reaction: cheatF(0.2)}}}
	if got := cheaterNotice(one); got != "Cheater: <b>Fulano</b>\nEssa partida não valeu, bora de novo!" {
		t.Fatalf("cheaterNotice com um = %q", got)
	}

	// No Telegram sai só o texto: sem foto, sem botões e sem a jogada respondendo.
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	defer srv.Close()
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{TG: tg, Site: "https://x", Log: slog.New(slog.NewTextHandler(io.Discard, nil)), view: v, state: NewState()}
	ev.Video, ev.ClipID = "https://allstar.gg/clip?clip=x", "x"
	b.sendParty(context.Background(), []int64{-100}, ev)
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if len(ft.sent) != 1 {
		t.Fatalf("o aviso de cheater é uma mensagem só, saíram %d", len(ft.sent))
	}
	m := ft.sent[0]
	if m["text"] != want || m["reply_markup"] != nil || m["photo"] != nil || m["video"] != nil || m["reply_parameters"] != nil {
		t.Fatalf("mensagem do aviso de cheater: %+v", m)
	}
}

// Regra: partida que a detecção automática tirou não se desmarca, se libera. A liberação fica
// gravada e um clique repetido não volta a tirar a partida.
func TestCheaterReleaseAuto(t *testing.T) {
	r := newCheatRig(t)
	build := func() *stats.View {
		s := r.world.Snapshot(t0)
		s.Cheaters = r.marks.Snapshot()
		s.Boards = map[string]store.MatchBoard{"duo-0": {ID: "duo-0", Players: []store.BoardPlayer{
			{ID: fake.ID(1), Name: "a", Team: 2, Rounds: 20},
			{ID: "76561198000000999", Name: "Fulano", Team: 3, Rounds: 20, Reaction: cheatF(0.2)}}}}
		return stats.Build(s, t0)
	}
	r.b.SetView(build())
	r.b.OnMarks = func() { r.b.SetView(build()) }
	friend := &User{ID: 7, Username: "alfa_tg"}
	if !r.b.view.Matches["duo-0"].Out() {
		t.Fatal("a detecção automática tinha que tirar a partida")
	}
	r.say(42, "private", friend, "/start cheat_duo-0")
	if got := r.last(42); !strings.Contains(got, "Time to Damage 200 ms de Fulano") || !strings.Contains(got, "Não era cheater?") {
		t.Fatalf("faltou oferecer a liberação: %q", got)
	}
	r.say(42, "private", friend, "/cheater")
	if got := r.last(42); !strings.Contains(got, "detectada automaticamente") {
		t.Fatalf("/cheater tinha que listar a partida da detecção: %q", got)
	}
	for range 2 {
		r.click(42, friend, "um:duo-0")
	}
	if mk := r.marks.Snapshot()["duo-0"]; !mk.Cleared || mk.By != "Alfa" || r.marks.Has("duo-0") {
		t.Fatalf("a liberação tinha que ficar gravada: %+v", mk)
	}
	if mi := r.b.view.Matches["duo-0"]; mi.Out() || mi.ClearedBy != "Alfa" {
		t.Fatalf("a partida liberada tinha que voltar para a conta: %+v", mi)
	}
}

// Regra: o aviso da partida espera a partida completa e a leitura do perfil de quem é de fora,
// para não sair limpo numa partida que vai sair da conta. Passados 30 minutos do fim, sai como estiver.
func TestPartyEsperaDeteccao(t *testing.T) {
	w := fake.New(t0)
	s := NewState()
	Diff(stats.Build(w.Snapshot(t0), t0), s, t0, "https://x")
	t1 := t0.Add(10 * time.Minute)
	w.AddGame(t1, fake.Game{ID: "trio-espera", Map: "de_ancient", Source: "matchmaking", Ago: 2 * time.Minute,
		Mine: 13, Them: 7, Team: []int{1, 2, 3}, Kills: map[int]int{1: 20, 2: 11, 3: 9}})
	aviso := func(snap *store.Snapshot, at time.Time) string {
		for _, e := range DiffCom(stats.Build(snap, at), s, at, "https://x", party.Config{Min: 3}) {
			if strings.HasPrefix(e.Key, "party:trio-espera:") {
				return e.Text
			}
		}
		return ""
	}
	snap := w.Snapshot(t1)
	if got := aviso(snap, t1); got != "" {
		t.Fatalf("sem a partida completa o aviso tinha que esperar: %s", got)
	}
	board := store.MatchBoard{ID: "trio-espera", Players: []store.BoardPlayer{
		{ID: fake.ID(1), Name: "a", Team: 2, Rounds: 20},
		{ID: "76561198000000998", Name: "Mirador", Team: 3, Rounds: 20}}}
	snap.Boards = map[string]store.MatchBoard{"trio-espera": board}
	if got := aviso(snap, t1); got != "" {
		t.Fatalf("com o perfil de quem é de fora ainda por ler, o aviso tinha que esperar: %s", got)
	}
	board.Players[1].AimRead, board.Players[1].AimFlag = true, true
	if got := aviso(snap, t1); got != "Cheater: <b>Mirador</b>\nEssa partida não valeu, bora de novo!" {
		t.Fatalf("com tudo lido, o aviso sai dizendo que teve cheater: %s", got)
	}

	// Outro caminho: a partida completa não veio, e passados 30 minutos o aviso sai como está.
	w.AddGame(t1, fake.Game{ID: "trio-tarde", Map: "de_nuke", Source: "matchmaking", Ago: 31 * time.Minute,
		Mine: 13, Them: 7, Team: []int{1, 2, 3}, Kills: map[int]int{1: 20, 2: 11, 3: 9}})
	var late bool
	for _, e := range DiffCom(stats.Build(w.Snapshot(t1), t1), s, t1, "https://x", party.Config{Min: 3}) {
		late = late || strings.HasPrefix(e.Key, "party:trio-tarde:")
	}
	if !late {
		t.Fatal("passado o teto de espera, o aviso tinha que sair")
	}
}

// comBoards põe a partida completa de cada partida do snapshot, como o refresh faria, para o aviso
// da partida não ficar esperando a detecção de cheater. Na partida de mentira só joga gente da
// lista, então ninguém fica com leitura de perfil pendente.
func comBoards(s *store.Snapshot) *store.Snapshot {
	s.Boards = map[string]store.MatchBoard{}
	for id, e := range s.Entries {
		if e == nil {
			continue
		}
		for _, m := range e.Matches {
			b := s.Boards[m.ID]
			b.ID, b.Map, b.FinishedAt = m.ID, m.Map, m.FinishedAt
			b.Players = append(b.Players, store.BoardPlayer{ID: id, Kills: m.Kills, Deaths: m.Deaths, Assists: m.Assists,
				Rounds: m.Rounds, Damage: m.Damage, Multi3k: m.Multi3k, Multi4k: m.Multi4k, Multi5k: m.Multi5k, Rating: m.Rating})
			s.Boards[m.ID] = b
		}
	}
	return s
}

// Regra: a partida marcada à mão como "tinha cheater" antes do aviso sair tem o mesmo aviso curto.
// A marca não diz quem era o cheater: sem detecção, sai só a frase; com detecção junto, os nomes.
// Sem foto, botão, link, vídeo ou placar.
func TestPartyAvisoCurtoMarcadaAMao(t *testing.T) {
	const frase = "Essa partida não valeu, bora de novo!"
	for _, c := range []struct {
		name  string
		board []store.BoardPlayer
		want  string
	}{
		{"só a marca", nil, frase},
		{"marca e detecção", []store.BoardPlayer{{ID: "76561198000000999", Name: "Fulano", Team: 3, Rounds: 20, Preaim: cheatF(2), AimRead: true}},
			"Cheater: <b>Fulano</b>\n" + frase},
	} {
		w := fake.New(t0)
		s := NewState()
		Diff(stats.Build(comBoards(w.Snapshot(t0)), t0), s, t0, "https://x")
		t1 := t0.Add(10 * time.Minute)
		w.AddGame(t1, fake.Game{ID: "trio-marcada", Map: "de_ancient", Source: "matchmaking", Ago: 2 * time.Minute,
			Mine: 13, Them: 7, Team: []int{1, 2, 3}, Kills: map[int]int{1: 20, 2: 11, 3: 9}})
		snap := comBoards(w.Snapshot(t1))
		b := snap.Boards["trio-marcada"]
		b.Players = append(b.Players, c.board...)
		snap.Boards["trio-marcada"] = b
		snap.Cheaters = map[string]store.Mark{"trio-marcada": {By: "Alfa", At: t1}}
		var ev Event
		for _, e := range DiffCom(stats.Build(snap, t1), s, t1, "https://x", party.Config{Min: 3, Destaques: true}) {
			if strings.HasPrefix(e.Key, "party:trio-marcada:") {
				ev = e
			}
		}
		if ev.Text != c.want {
			t.Errorf("%s: aviso %q, queria %q", c.name, ev.Text, c.want)
		}
		if !ev.Bare || ev.Photo != "" || ev.URL != "" || ev.Video != "" {
			t.Errorf("%s: o aviso vai só com o texto: %+v", c.name, ev)
		}
	}
}
