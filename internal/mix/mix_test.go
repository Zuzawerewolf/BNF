package mix

import (
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/store"
)

var t0 = time.Date(2026, 12, 7, 22, 0, 0, 0, time.UTC)

func withPlayers(n int, size int) Mix {
	m := New(fmt.Sprintf("%dx%d", size, size), t0)
	for i := range n {
		m.Join(Player{Name: fmt.Sprintf("p%d", i), Steam: fmt.Sprintf("s%d", i), TG: int64(i + 1), Rating: float64(90 - i*3)})
	}
	return m
}

func TestNewParsesMapAndSize(t *testing.T) {
	m := New("hoje 22h  Mirage 2x2", t0)
	if m.Map != "de_mirage" || m.Size != 2 || m.Title != "hoje 22h" || m.State != StateOpen {
		t.Fatalf("New = %+v", m)
	}
	if New("", t0).Size != 5 {
		t.Fatal("tamanho padrão tem que ser 5")
	}
}

func TestJoinLeave(t *testing.T) {
	m := New("", t0)
	if err := m.Join(Player{Name: "Zuza", TG: 1}); err != nil {
		t.Fatal(err)
	}
	if err := m.Join(Player{Name: "Zuza de novo", TG: 1}); !errors.Is(err, ErrIn) {
		t.Fatalf("entrar duas vezes: %v", err)
	}
	if err := m.Join(Player{Name: "Convidado"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Join(Player{Name: "convidado"}); !errors.Is(err, ErrIn) {
		t.Fatalf("convidado repetido: %v", err)
	}
	if err := m.Leave(1, ""); err != nil || len(m.Players) != 1 {
		t.Fatalf("sair: %v %d", err, len(m.Players))
	}
}

func TestShape(t *testing.T) {
	cases := []struct{ n, size, teams, per int }{
		{10, 5, 2, 5}, {13, 5, 2, 5}, {15, 5, 3, 5}, {22, 5, 4, 5}, {8, 5, 2, 4}, {7, 5, 2, 3}, {1, 5, 0, 0}, {5, 2, 2, 2},
	}
	for _, c := range cases {
		if k, per := Shape(c.n, c.size); k != c.teams || per != c.per {
			t.Errorf("Shape(%d,%d) = %d,%d; quero %d,%d", c.n, c.size, k, per, c.teams, c.per)
		}
	}
}

func TestDrawBalancesAndBenchesLastArrivals(t *testing.T) {
	m := withPlayers(12, 5)
	if err := m.Draw(mrand.New(mrand.NewPCG(1, 2)), t0); err != nil {
		t.Fatal(err)
	}
	if len(m.Teams) != 2 || len(m.Bench) != 2 || m.Bench[0].Name != "p10" {
		t.Fatalf("times %d reserva %v", len(m.Teams), m.Bench)
	}
	a, b := m.Teams[0].Rating(), m.Teams[1].Rating()
	if d := a - b; d > 2 || d < -2 {
		t.Fatalf("times desequilibrados: %.1f x %.1f", a, b)
	}
	if len(m.Games) != 1 || m.Next() != 0 {
		t.Fatalf("chave de 2 times: %+v", m.Games)
	}
}

func TestBracketFourTeams(t *testing.T) {
	m := withPlayers(20, 5)
	if err := m.Draw(nil, t0); err != nil {
		t.Fatal(err)
	}
	if len(m.Games) != 3 || m.GameLabel(2) != "Final" {
		t.Fatalf("chave: %+v", m.Games)
	}
	if err := m.Result(2, 0, 0, 0, "", false, t0); !errors.Is(err, ErrGame) {
		t.Fatalf("final sem times: %v", err)
	}
	m.Result(0, 0, 13, 7, "", false, t0)
	m.Result(1, 1, 9, 13, "", false, t0)
	if g := m.Games[2]; g.A != 0 || g.B != 2 {
		t.Fatalf("final = %+v", g)
	}
	m.Result(2, 1, 0, 0, "", false, t0)
	if m.State != StateDone || m.Champion() != 2 {
		t.Fatalf("estado %s campeão %d", m.State, m.Champion())
	}
	// Corrigir a semi troca o finalista e apaga o resultado da final.
	m.Result(0, 1, 7, 13, "", false, t0)
	if m.Games[2].A != 3 || m.Games[2].Played() || m.State != StateClosed {
		t.Fatalf("depois da correção: %+v %s", m.Games[2], m.State)
	}
}

func TestReopenOnlyBeforeResults(t *testing.T) {
	m := withPlayers(10, 5)
	m.Draw(nil, t0)
	if err := m.Reopen(); err != nil || m.State != StateOpen || m.Teams != nil {
		t.Fatalf("reabrir: %v %+v", err, m)
	}
	m.Draw(nil, t0)
	m.Result(0, 0, 0, 0, "", false, t0)
	if err := m.Reopen(); !errors.Is(err, ErrState) {
		t.Fatalf("reabrir depois do resultado: %v", err)
	}
}

func TestDetectFromLeetify(t *testing.T) {
	m := withPlayers(10, 5)
	m.Draw(nil, t0)
	a, b := m.Teams[0].Players[0].Steam, m.Teams[1].Players[0].Steam
	pms := map[string][]store.PlayerMatch{
		a: {{ID: "old", FinishedAt: t0.Add(-3 * time.Hour), Outcome: "win"}, {ID: "x", FinishedAt: t0.Add(50 * time.Minute), Outcome: "loss", MyScore: 10, TheirScore: 13}},
		b: {{ID: "x", FinishedAt: t0.Add(50 * time.Minute), Outcome: "win", MyScore: 13, TheirScore: 10}},
	}
	side, sa, sb, id, ok := m.Detect(0, func(s string) []store.PlayerMatch { return pms[s] })
	if !ok || side != 1 || sa != 10 || sb != 13 || id != "x" {
		t.Fatalf("Detect = %d %d %d %q %v", side, sa, sb, id, ok)
	}
	// Partida com gente de um time só não é o mix.
	delete(pms, b)
	if _, _, _, _, ok := m.Detect(0, func(s string) []store.PlayerMatch { return pms[s] }); ok {
		t.Fatal("achou partida sem o outro time")
	}
}

func TestStore(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := New("teste", t0)
	m.Chat = 42
	if err := s.Add(m); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(m.ID, func(m *Mix) error { return m.Join(Player{Name: "a", TG: 7}) }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(m.ID, func(m *Mix) error { return m.Join(Player{Name: "a", TG: 7}) }); !errors.Is(err, ErrIn) {
		t.Fatalf("erro tem que voltar: %v", err)
	}
	got, ok := s.Active(42, t0.Add(time.Hour))
	if !ok || len(got.Players) != 1 {
		t.Fatalf("Active = %+v %v", got, ok)
	}
	if _, ok := s.Active(42, t0.Add(25*time.Hour)); ok {
		t.Fatal("mix de ontem ainda ativo")
	}
	s.Update(m.ID, func(m *Mix) error {
		m.Join(Player{Name: "b", TG: 8})
		return m.Draw(nil, t0)
	})
	if _, ok := s.ForClip(7, t0.Add(2*time.Hour)); !ok {
		t.Fatal("clipe de quem jogou não achou o mix")
	}
	if _, ok := s.ForClip(9, t0.Add(2*time.Hour)); ok {
		t.Fatal("clipe de quem não jogou entrou no mix")
	}
}

func TestHourVotesRematchWins(t *testing.T) {
	now := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC) // 12h em Brasília
	// 2x2: sem veto, o mapa sai da votação.
	m := New("hoje 22h 2x2", now)
	if m.At.In(brt).Hour() != 22 || m.At.In(brt).Day() != 8 {
		t.Fatalf("horário: %v", m.At.In(brt))
	}
	if n := New("amanhã 21:30", now); n.At.In(brt).Day() != 9 || n.At.In(brt).Minute() != 30 {
		t.Fatalf("amanhã: %v", n.At.In(brt))
	}
	if n := New("5x5 mirage", now); !n.At.IsZero() {
		t.Fatal("5x5 não é horário")
	}
	for i := 1; i <= 4; i++ {
		m.Join(Player{Name: fmt.Sprint(i), TG: int64(i), Steam: fmt.Sprint("s", i)})
	}
	m.Vote(1, "de_nuke")
	m.Vote(2, "de_nuke")
	m.Vote(3, "de_mirage")
	m.Vote(3, "de_nuke")
	if m.VoteWinner() != "de_nuke" || m.VoteCount()["de_mirage"] != 0 {
		t.Fatalf("votos: %v", m.VoteCount())
	}
	m.Draw(nil, now)
	if m.Map != "de_nuke" {
		t.Fatalf("o sorteio tinha que usar o mapa mais votado: %q", m.Map)
	}
	m.Result(0, 0, 13, 5, "", false, now)
	r := Rematch(m, now)
	if r.ID == m.ID || len(r.Players) != 4 || r.State != StateOpen || r.Map != "de_nuke" {
		t.Fatalf("revanche: %+v", r)
	}
	w := Wins([]Mix{m})
	if len(w) != 2 {
		t.Fatalf("vitórias: %v", w)
	}
}

func TestDraftMVPElo(t *testing.T) {
	now := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	m := New("", now)
	for i := 1; i <= 6; i++ {
		m.Join(Player{Name: fmt.Sprint("p", i), TG: int64(i), Steam: fmt.Sprint("s", i), Rating: float64(100 - i)})
	}
	if err := m.StartDraft(now); err != nil || m.State != StateDraft {
		t.Fatalf("draft: %v %s", err, m.State)
	}
	// Capitães: p1 (time 0) e p2 (time 1). O time 1 escolhe primeiro.
	if err := m.Pick(1, "p3", false, now); err != ErrNotCaptain {
		t.Fatalf("capitão do time 0 não podia escolher primeiro: %v", err)
	}
	if err := m.Pick(2, "p3", false, now); err != nil {
		t.Fatal(err)
	}
	m.Pick(1, "p4", false, now)
	m.Pick(1, "p5", false, now)
	m.Pick(2, "p6", false, now)
	if m.State != StateClosed || len(m.Teams[0].Players) != 3 || len(m.Teams[1].Players) != 3 {
		t.Fatalf("depois da escolha: %s %+v", m.State, m.Teams)
	}
	m.Result(0, 1, 9, 13, "", false, now)
	if err := m.VoteMVP(3, "p3"); err != nil {
		t.Fatal(err)
	}
	m.VoteMVP(4, "p3")
	m.VoteMVP(5, "p1")
	if name, n := m.MVP(); name != "p3" || n != 2 {
		t.Fatalf("MVP: %s %d", name, n)
	}
	elo := Elo([]Mix{m})
	if elo["s2"] <= 1000 || elo["s1"] >= 1000 {
		t.Fatalf("elo: %v", elo)
	}
}

func TestExpired(t *testing.T) {
	at := t0
	open := New("", at.Add(-2*time.Hour))
	open.At = at
	draft := withPlayers(4, 2)
	draft.StartDraft(t0)
	draft.At = at
	closed := withPlayers(4, 2)
	closed.Draw(nil, t0)
	closed.At = at
	// Três times: o primeiro jogo anotado deixa o mix em jogo, ainda Closed.
	played := withPlayers(6, 2)
	played.Draw(nil, t0)
	played.At = at
	played.Result(0, 0, 13, 9, "", false, t0.Add(time.Hour))
	done := withPlayers(4, 2)
	done.Draw(nil, t0)
	done.At = at
	done.Result(0, 0, 13, 9, "", false, t0.Add(time.Hour))
	// O caso da revisão: marcado para as 20h, times sorteados à 1h30 e ainda sem placar.
	lateDraw := withPlayers(4, 2)
	lateDraw.At = at
	lateDraw.Draw(nil, at.Add(5*time.Hour+30*time.Minute))
	// Capitães que começaram a escolher tarde: conta a partir da última escolha.
	lateDraft := withPlayers(6, 3)
	lateDraft.At = at
	lateDraft.StartDraft(at.Add(4 * time.Hour))
	lateDraft.Pick(lateDraft.Teams[lateDraft.Draft.Turn()].Players[0].TG, lateDraft.Draft.Pool[0].Name, true, at.Add(5*time.Hour))
	canceled := New("", at.Add(-2*time.Hour))
	canceled.At = at
	canceled.Cancel()
	noHour := New("", t0)

	if played.State != StateClosed || done.State != StateDone || draft.State != StateDraft || lateDraft.State != StateDraft {
		t.Fatalf("estados de partida: %s %s %s", played.State, done.State, draft.State)
	}
	cases := []struct {
		name string
		m    Mix
		now  time.Time
		want bool
	}{
		{"aberto depois da folga", open, at.Add(LateGrace + time.Minute), true},
		{"aberto antes da folga", open, at.Add(5*time.Hour + 59*time.Minute), false},
		{"aberto bem na folga", open, at.Add(LateGrace), false},
		{"capitães escolhendo depois da folga", draft, at.Add(7 * time.Hour), true},
		{"times prontos: ainda dá pro Leetify achar o placar", closed, at.Add(7 * time.Hour), false},
		{"times prontos depois da janela do placar", closed, t0.Add(ClipWindow + time.Minute), true},
		{"times prontos antes da folga", closed, at.Add(time.Hour), false},
		{"sorteio tarde, 20 min depois", lateDraw, at.Add(LateGrace + time.Minute), false},
		{"sorteio tarde, depois da janela", lateDraw, at.Add(5*time.Hour + 30*time.Minute + ClipWindow + time.Minute), true},
		{"capitães escolhendo tarde, antes da folga da última escolha", lateDraft, at.Add(10 * time.Hour), false},
		{"capitães escolhendo tarde, depois da folga da última escolha", lateDraft, at.Add(11*time.Hour + time.Minute), true},
		{"sem horário depois de 24h", noHour, t0.Add(StaleAfter + time.Minute), true},
		{"sem horário antes de 24h", noHour, t0.Add(23 * time.Hour), false},
		{"com um jogo anotado", played, at.Add(48 * time.Hour), false},
		{"encerrado", done, at.Add(48 * time.Hour), false},
		{"cancelado", canceled, at.Add(48 * time.Hour), false},
	}
	for _, c := range cases {
		if got := c.m.Expired(c.now); got != c.want {
			t.Errorf("%s: Expired = %v, queria %v", c.name, got, c.want)
		}
	}
}

func TestStoreExpire(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	old := New("velho", t0.Add(-time.Hour))
	old.At = t0
	fresh := New("novo", t0.Add(5*time.Hour))
	done := withPlayers(4, 2)
	done.Draw(nil, t0)
	done.Result(0, 1, 9, 13, "", false, t0)
	for _, m := range []Mix{old, fresh, done} {
		if err := s.Add(m); err != nil {
			t.Fatal(err)
		}
	}
	now := t0.Add(LateGrace + time.Hour)
	gone, err := s.Drop(now, []string{old.ID, fresh.ID, done.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(gone) != 1 || gone[0].ID != old.ID {
		t.Fatalf("removidos: %+v", gone)
	}
	if _, ok := s.Get(old.ID); ok {
		t.Fatal("o vencido continua no arquivo")
	}
	if _, ok := s.Get(fresh.ID); !ok {
		t.Fatal("o novo saiu junto")
	}
	if _, ok := s.Get(done.ID); !ok {
		t.Fatal("o encerrado saiu junto")
	}
	// Outra instância lendo o arquivo vê o mesmo.
	other, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(other.List()); n != 2 {
		t.Fatalf("no arquivo ficaram %d", n)
	}

	// Sem nada vencido, o arquivo não é regravado (regravar troca o arquivo pelo .tmp).
	path := filepath.Join(dir, "mix.json")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if e := s.Expiring(now); len(e) != 0 {
		t.Fatalf("ainda vencidos: %+v", e)
	}
	gone, err = s.Drop(now, []string{fresh.ID, done.ID})
	if err != nil || len(gone) != 0 {
		t.Fatalf("segunda passada: %+v %v", gone, err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(path)
	if !os.SameFile(before, after) || !after.ModTime().Equal(before.ModTime()) || string(raw) != string(again) {
		t.Fatal("o arquivo foi regravado sem nada vencido")
	}
}
