package mix

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

// vetoMix é um 5x5 que fechou com quatro (dois times de dois), sem mapa: o veto começa sozinho.
func vetoMix(t *testing.T) Mix {
	t.Helper()
	m := withPlayers(4, 5)
	if err := m.Draw(nil, t0); err != nil {
		t.Fatal(err)
	}
	if m.Veto == nil || m.Map != "" || !m.Vetoing() {
		t.Fatalf("o veto tinha que começar sozinho: %+v", m.Veto)
	}
	return m
}

func capOf(m Mix, team int) int64 { return m.Teams[team].Players[0].TG }

func TestVetoTurnsUntilOneMapLeft(t *testing.T) {
	m := vetoMix(t)
	v := m.Veto
	first := v.First
	// Time de nota média menor começa.
	if m.Teams[first].Rating() > m.Teams[1-first].Rating() {
		t.Fatalf("começou o time de nota maior: %d", first)
	}
	for i := 0; i < len(VetoPool)-1; i++ {
		turn := v.Turn()
		if want := (first + i) % 2; turn != want {
			t.Fatalf("ban %d: vez do %d, queria %d", i, turn, want)
		}
		// O outro capitão não bane fora da vez.
		if err := m.BanMap(capOf(m, 1-turn), "", v.Left()[0], false); !errors.Is(err, ErrNotTurn) {
			t.Fatalf("ban fora da vez: %v", err)
		}
		mp := v.Left()[0]
		if err := m.BanMap(capOf(m, turn), "", mp, false); err != nil {
			t.Fatalf("ban %d: %v", i, err)
		}
		// O mesmo capitão não bane duas vezes seguidas.
		if !v.Done() {
			if err := m.BanMap(capOf(m, turn), "", v.Left()[0], false); !errors.Is(err, ErrNotTurn) {
				t.Fatalf("ban duas vezes seguidas: %v", err)
			}
		}
		if b := v.Bans[len(v.Bans)-1]; b.Map != mp || b.Team != turn || b.By != m.Teams[turn].Players[0].Name || b.Proxy {
			t.Fatalf("ban guardado errado: %+v", b)
		}
	}
	if last := v.Bans[len(v.Bans)-1].Team; last != 1-first || v.Last() != last {
		t.Fatalf("com 9 mapas o último ban é do time de nota maior: %d", last)
	}
	if !v.Done() || m.Map != "de_train" || m.Vetoing() {
		t.Fatalf("fim do veto: mapa %q sobram %v", m.Map, v.Left())
	}
	if err := m.BanMap(capOf(m, v.Turn()), "", "de_train", false); !errors.Is(err, ErrState) {
		t.Fatalf("banir depois do fim: %v", err)
	}
}

func TestVetoRefusals(t *testing.T) {
	m := vetoMix(t)
	turn := m.Veto.Turn()
	notCaptain := m.Teams[turn].Players[1].TG
	if err := m.BanMap(notCaptain, "", "de_nuke", false); !errors.Is(err, ErrNotCaptain) {
		t.Fatalf("quem não é capitão: %v", err)
	}
	if err := m.BanMap(999, "", "de_nuke", false); !errors.Is(err, ErrNotCaptain) {
		t.Fatalf("quem nem joga: %v", err)
	}
	if err := m.BanMap(0, "", "de_nuke", false); !errors.Is(err, ErrNotCaptain) {
		t.Fatalf("sem Telegram: %v", err)
	}
	if err := m.BanMap(capOf(m, turn), "", "de_vertigo", false); !errors.Is(err, ErrMap) {
		t.Fatalf("mapa fora do pool: %v", err)
	}
	m.BanMap(capOf(m, turn), "", "de_nuke", false)
	if err := m.BanMap(capOf(m, 1-turn), "", "de_nuke", false); !errors.Is(err, ErrMap) {
		t.Fatalf("mapa já banido: %v", err)
	}
	// Admin de fora bane pelo time da vez; admin que joga no outro time, não.
	if err := m.BanMap(999, "", "de_mirage", true); err != nil || !m.Veto.Bans[1].Proxy || m.Veto.Bans[1].Team != 1-turn {
		t.Fatalf("admin pelo capitão ausente: %v %+v", err, m.Veto.Bans)
	}
	if err := m.BanMap(m.Teams[1-turn].Players[1].TG, "", "de_inferno", true); !errors.Is(err, ErrNotTurn) {
		t.Fatalf("admin do outro time banindo pelo adversário: %v", err)
	}
}

func TestVetoCaptainWithoutTelegram(t *testing.T) {
	m := New("", t0)
	m.Join(Player{Name: "Visita", Rating: 99})
	m.Join(Player{Name: "a", TG: 1, Rating: 10})
	m.Join(Player{Name: "b", TG: 2, Rating: 60})
	m.Join(Player{Name: "c", TG: 3, Rating: 50})
	m.Draw(nil, t0)
	vt := -1
	for i, tm := range m.Teams {
		if tm.Players[0].Name == "Visita" {
			vt = i
		}
	}
	if vt < 0 || m.Veto == nil {
		t.Fatalf("times: %+v", m.Teams)
	}
	if m.Veto.Turn() != vt {
		m.BanMap(capOf(m, 1-vt), "", "de_nuke", false)
	}
	mate := m.Teams[vt].Players[1]
	if err := m.BanMap(mate.TG, "", "de_anubis", false); err != nil {
		t.Fatalf("colega do capitão sem Telegram: %v", err)
	}
	if b := m.Veto.Bans[len(m.Veto.Bans)-1]; b.By != mate.Name || b.Proxy {
		t.Fatalf("ban: %+v", b)
	}
}

func TestVetoFixedMapAndReset(t *testing.T) {
	m := withPlayers(4, 2)
	m.Map = "de_mirage"
	m.Draw(nil, t0)
	if m.Veto != nil || m.Map != "de_mirage" {
		t.Fatal("mapa marcado no comando não tem veto sozinho")
	}
	if err := m.StartVeto(); err != nil || m.Map != "" || m.Veto.Prev != "de_mirage" {
		t.Fatalf("pedir veto: %v %+v", err, m.Veto)
	}
	if err := m.StartVeto(); !errors.Is(err, ErrState) {
		t.Fatalf("veto em dobro: %v", err)
	}
	m.BanMap(capOf(m, m.Veto.Turn()), "", "de_nuke", false)
	// Sortear de novo zera o veto e volta o mapa marcado.
	m.Draw(nil, t0)
	if m.Veto != nil || m.Map != "de_mirage" {
		t.Fatalf("sortear de novo: %+v %q", m.Veto, m.Map)
	}
	m.StartVeto()
	if err := m.Reopen(); err != nil || m.Veto != nil || m.Map != "de_mirage" {
		t.Fatalf("voltar pra lista: %v %+v %q", err, m.Veto, m.Map)
	}

	// Sem mapa: o veto volta a começar a cada sorteio, do zero.
	n := vetoMix(t)
	n.BanMap(capOf(n, n.Veto.Turn()), "", "de_nuke", false)
	n.Draw(nil, t0)
	if n.Veto == nil || len(n.Veto.Bans) != 0 {
		t.Fatalf("veto depois de sortear de novo: %+v", n.Veto)
	}
	// Placar dado: nada de banir nem de recomeçar o veto.
	n.Result(0, 0, 13, 4, "", false, t0)
	if err := n.BanMap(capOf(n, n.Veto.Turn()), "", "de_nuke", false); !errors.Is(err, ErrState) {
		t.Fatalf("banir depois do placar: %v", err)
	}
	// Revanche não leva o veto.
	if r := Rematch(n, t0); r.Veto != nil {
		t.Fatal("revanche com veto velho")
	}
	// Cancelado não bane.
	c := vetoMix(t)
	c.Cancel()
	if err := c.BanMap(capOf(c, c.Veto.Turn()), "", "de_nuke", false); !errors.Is(err, ErrState) {
		t.Fatalf("banir em mix cancelado: %v", err)
	}
}

func TestVetoOnlyTwoTeams(t *testing.T) {
	m := withPlayers(15, 5)
	m.Draw(nil, t0)
	if len(m.Teams) != 3 || m.Veto != nil || m.StartVeto() == nil {
		t.Fatal("mix de 3 times não tem veto")
	}
}

func TestVetoAfterDraft(t *testing.T) {
	m := withPlayers(4, 5)
	m.StartDraft(t0)
	m.Pick(m.Teams[1].Players[0].TG, m.Draft.Pool[0].Name, false, t0)
	m.Pick(m.Teams[0].Players[0].TG, m.Draft.Pool[0].Name, false, t0)
	if m.State != StateClosed || m.Veto == nil {
		t.Fatalf("veto depois do draft: %s %+v", m.State, m.Veto)
	}
}

func TestVetoOldJSONAndStore(t *testing.T) {
	dir := t.TempDir()
	old := `[{"id":"abc","map":"de_nuke","size":5,"state":"closed","players":[],"teams":[{"name":"Azul","players":[{"name":"a"}]},{"name":"Vermelho","players":[{"name":"b"}]}],"games":[{"a":0,"b":1,"from_a":-1,"from_b":-1,"winner":-1}],"created_at":"2026-12-01T22:00:00Z"}]`
	os.WriteFile(filepath.Join(dir, "mix.json"), []byte(old), 0o600)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := s.Get("abc")
	if !ok || m.Veto != nil || m.Map != "de_nuke" || m.Vetoing() {
		t.Fatalf("mix.json antigo: %+v", m)
	}
	raw, _ := json.Marshal(m)
	if string(raw) == "" || json.Valid(raw) == false || containsKey(raw, "veto") {
		t.Fatalf("veto vazio não vai pro JSON: %s", raw)
	}

	// Dois cliques ao mesmo tempo no mesmo mapa: só um bane.
	v := vetoMix(t)
	if err := s.Add(v); err != nil {
		t.Fatal(err)
	}
	turn := v.Veto.Turn()
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.Update(v.ID, func(x *Mix) error { return x.BanMap(capOf(*x, turn), "", "de_nuke", false) })
		}()
	}
	wg.Wait()
	okN := 0
	for _, err := range errs {
		if err == nil {
			okN++
		}
	}
	got, _ := s.Get(v.ID)
	if okN != 1 || len(got.Veto.Bans) != 1 {
		t.Fatalf("cliques simultâneos: %d bans ok, %+v", okN, got.Veto.Bans)
	}
	// Erro dentro do Update não suja o que está em memória.
	s.Update(v.ID, func(x *Mix) error {
		x.Veto.Bans = append(x.Veto.Bans, Ban{Map: "de_mirage"})
		x.Teams[0].Players[0].Name = "sujo"
		return ErrState
	})
	got, _ = s.Get(v.ID)
	if len(got.Veto.Bans) != 1 || got.Teams[0].Players[0].Name == "sujo" {
		t.Fatalf("erro sujou a memória: %+v", got.Veto.Bans)
	}
}

func containsKey(raw []byte, k string) bool {
	var obj map[string]any
	json.Unmarshal(raw, &obj)
	_, ok := obj[k]
	return ok
}

// Voto antigo (de quando a lista dava 3 times) não cancela o veto de 2 times.
func TestVetoIgnoresOldVotes(t *testing.T) {
	for _, draft := range []bool{false, true} {
		m := withPlayers(15, 5)
		m.Vote(1, "de_mirage")
		m.Vote(2, "de_mirage")
		for i := 11; i <= 15; i++ {
			m.Leave(int64(i), "")
		}
		if draft {
			m.StartDraft(t0)
			for m.Draft != nil {
				m.Pick(0, m.Draft.Pool[0].Name, true, t0)
			}
		} else {
			m.Draw(nil, t0)
		}
		if m.Map != "" || m.Veto == nil || !m.Vetoing() {
			t.Fatalf("draft=%v: mapa %q veto %+v", draft, m.Map, m.Veto)
		}
	}
	// Com 3 times o voto vale.
	m := withPlayers(15, 5)
	m.Vote(1, "de_mirage")
	m.Draw(nil, t0)
	if m.Map != "de_mirage" || m.Veto != nil {
		t.Fatalf("3 times: %q %+v", m.Map, m.Veto)
	}
}

// Placar no meio do veto: o veto para, o mapa fica o da partida ou o de antes.
func TestVetoCutByResult(t *testing.T) {
	m := vetoMix(t)
	m.BanMap(capOf(m, m.Veto.Turn()), "", "de_nuke", false)
	if err := m.Result(0, 0, 13, 5, "", false, t0); err != nil {
		t.Fatal(err)
	}
	if !m.Veto.Cut || m.Vetoing() || m.Map != "" {
		t.Fatalf("placar no veto: %+v %q", m.Veto, m.Map)
	}
	m.Undo()
	if m.Vetoing() {
		t.Fatal("desfazer o placar voltou o veto")
	}

	// Mapa marcado + veto pedido: volta o marcado.
	f := withPlayers(4, 5)
	f.Map = "de_mirage"
	f.Draw(nil, t0)
	f.StartVeto()
	f.Result(0, 1, 9, 13, "", false, t0)
	if f.Map != "de_mirage" || !f.Veto.Cut {
		t.Fatalf("mapa de antes: %q", f.Map)
	}

	// O Leetify diz o mapa: vale o da partida.
	l := vetoMix(t)
	l.PlayedOn("de_anubis")
	l.Result(0, 0, 13, 2, "x", true, t0)
	if l.Map != "de_anubis" || !l.Veto.Cut {
		t.Fatalf("mapa da partida: %q", l.Map)
	}
}

// A revanche veta de novo: não herda o mapa que sobrou do veto.
func TestRematchAfterVeto(t *testing.T) {
	m := vetoMix(t)
	for !m.Veto.Done() {
		m.BanMap(capOf(m, m.Veto.Turn()), "", m.Veto.Left()[0], false)
	}
	if r := Rematch(m, t0); r.Map != "" {
		t.Fatalf("revanche herdou o mapa do veto: %q", r.Map)
	}
	f := withPlayers(4, 5)
	f.Map = "de_mirage"
	f.Draw(nil, t0)
	f.StartVeto()
	if r := Rematch(f, t0); r.Map != "de_mirage" {
		t.Fatalf("revanche perdeu o mapa marcado: %q", r.Map)
	}
}

// 2x2 não tem veto automático: o mapa fica pelo voto, como antes.
func TestNoAutoVetoInWingman(t *testing.T) {
	m := withPlayers(4, 2)
	m.Vote(1, "de_inferno")
	m.Draw(nil, t0)
	if m.Veto != nil || m.Map != "de_inferno" {
		t.Fatalf("2x2: %+v %q", m.Veto, m.Map)
	}
	n := withPlayers(4, 2)
	n.Draw(nil, t0)
	if n.Veto != nil || n.Map != "" {
		t.Fatalf("2x2 sem voto: %+v %q", n.Veto, n.Map)
	}
}

// Time sem ninguém no Telegram: quem marcou o mix bane por ele.
func TestVetoOpenerBansForTeamWithoutTelegram(t *testing.T) {
	m := New("", t0)
	m.By = 50
	m.Join(Player{Name: "g1", Rating: 90})
	m.Join(Player{Name: "a", TG: 1, Rating: 80})
	m.Join(Player{Name: "b", TG: 2, Rating: 70})
	m.Join(Player{Name: "g2", Rating: 60})
	m.Draw(nil, t0)
	gt := -1
	for i, tm := range m.Teams {
		if m.noTelegram(i) {
			gt = i
		}
		_ = tm
	}
	if gt < 0 || m.Veto == nil {
		t.Fatalf("times: %+v", m.Teams)
	}
	if m.Veto.Turn() != gt {
		if err := m.BanMap(50, "Zuza", "de_nuke", false); !errors.Is(err, ErrNotCaptain) {
			t.Fatalf("quem marcou banindo por time com Telegram: %v", err)
		}
		m.BanMap(capOf(m, 1-gt), "", "de_nuke", false)
	}
	if err := m.BanMap(51, "Outro", "de_anubis", false); !errors.Is(err, ErrNotCaptain) {
		t.Fatalf("qualquer um banindo pelo time sem Telegram: %v", err)
	}
	if err := m.BanMap(50, "Zuza", "de_anubis", false); err != nil {
		t.Fatalf("quem marcou: %v", err)
	}
	if b := m.Veto.Bans[len(m.Veto.Bans)-1]; !b.Proxy || b.By != "Zuza" || b.Team != gt {
		t.Fatalf("ban por quem marcou: %+v", b)
	}
}

func TestVetoOldPoolEndsWithFirst(t *testing.T) {
	// Veto salvo antes do Cache entrar: 8 mapas, 7 bans, o primeiro também fecha.
	v := &Veto{Pool: []string{"a", "b", "c", "d", "e", "f", "g", "h"}, First: 1}
	if v.Last() != 1 {
		t.Fatal("com 8 mapas o último ban é do time que começou")
	}
	v.Pool = VetoPool
	if len(VetoPool) != 9 || !slices.Contains(VetoPool, "de_cache") || v.Last() != 0 {
		t.Fatalf("pool novo: %v, último ban do %d", VetoPool, v.Last())
	}
}
