package highlight

import (
	"fmt"
	"strings"
	"testing"
)

const (
	zuza  = "76561198000000001"
	acey  = "76561198000000002"
	rival = "76561198000000099"
)

func k(tick, round int, killer, weapon string, opts ...func(*Kill)) Kill {
	x := Kill{Tick: tick, Round: round, Killer: killer, Victim: rival, Weapon: weapon}
	for _, o := range opts {
		o(&x)
	}
	return x
}

func hs(k *Kill)   { k.Headshot = true }
func wall(k *Kill) { k.Wallbang = true }
func ns(k *Kill)   { k.NoScope = true }

func match() Match {
	return Match{
		Map: "de_mirage", TickRate: 64,
		Names: map[string]string{zuza: "Zuza", acey: "Acey"},
		Rounds: []Round{
			{Num: 1, StartTick: 1000, EndTick: 9000, Winner: "T"},
			{Num: 2, StartTick: 10000, EndTick: 19000, Winner: "CT", ClutchBy: acey, ClutchVs: 3, ClutchSide: "CT"},
			{Num: 3, StartTick: 20000, EndTick: 29000, Winner: "T"},
		},
		Kills: []Kill{
			// Round 1: 4K do Zuza, rápido e com HS.
			k(2000, 1, zuza, "AK-47", hs), k(2060, 1, zuza, "AK-47", hs), k(2200, 1, zuza, "AK-47"), k(2600, 1, zuza, "AK-47", hs),
			// Round 2: clutch 1v3 do Acey com wallbang.
			k(14000, 2, acey, "M4A1-S", wall), k(15000, 2, acey, "M4A1-S"), k(16500, 2, acey, "M4A1-S", hs),
			// Round 3: 1 kill de quem não é da matilha, e um 2K comum do Zuza (não chega no mínimo).
			k(21000, 3, rival, "AWP"), k(22000, 3, zuza, "Glock-18"), k(22500, 3, zuza, "Glock-18"),
			// Teamkill não conta.
			{Tick: 23000, Round: 3, Killer: zuza, Victim: acey, Weapon: "AK-47", Teamkill: true},
		},
	}
}

func TestFindPicksTheRightMoments(t *testing.T) {
	got := Find(match(), map[string]bool{zuza: true, acey: true}, Defaults())
	if len(got) != 2 {
		t.Fatalf("queria 2 lances, veio %d: %+v", len(got), got)
	}
	four, clutch := got[0], got[1]
	if four.Steam64 != zuza || len(four.Kills) != 4 || four.Round != 1 {
		t.Fatalf("4K: %+v", four)
	}
	if four.Title != "Mirage AK-47 4K" {
		t.Fatalf("título do 4K: %q", four.Title)
	}
	// O trecho ganha 1,5 s de abertura (sem tiros no teste) e 1,5 s de respiro no fim, que
	// também vale para a janela corrida.
	if four.StartTick != 2000-3*64 || four.EndTick != 2600+2*64+96 || four.Parts[0].EndTick != 2600+2*64+96 || len(four.Parts) != 1 || four.Parts[0].StartTick != 2000-3*64-96 {
		t.Fatalf("janela do 4K: %d..%d %+v", four.StartTick, four.EndTick, four.Parts)
	}
	if clutch.Clutch != 3 || !strings.Contains(clutch.Title, "1V3 Clutch") || !strings.Contains(clutch.Title, "Wallbang") {
		t.Fatalf("clutch: %+v", clutch)
	}
	// As kills do clutch estão a 15 s ou mais umas das outras: viram 3 trechos, sem o tempo
	// morto entre elas.
	want := []Part{{14000 - 3*64 - 96, 14000 + 2*64}, {15000 - 3*64, 15000 + 2*64}, {16500 - 3*64, 16500 + 2*64 + 96}}
	if fmt.Sprint(clutch.Parts) != fmt.Sprint(want) {
		t.Fatalf("trechos do clutch: %+v", clutch.Parts)
	}
	// A janela corrida (captura de tela) continua até 30 s, ficando com o fim, mais o respiro.
	if clutch.EndTick-clutch.StartTick != 30*64+96 || clutch.EndTick != 16500+2*64+96 {
		t.Fatalf("janela do clutch: %d..%d", clutch.StartTick, clutch.EndTick)
	}
	if got := clutch.CutSeconds(64); got != 18 {
		t.Fatalf("trechos somam %v s", got)
	}
	if four.Key("m1") != "m1:"+zuza+":r1:2000" {
		t.Fatalf("key: %s", four.Key("m1"))
	}
}

func TestFindOnlyPack(t *testing.T) {
	got := Find(match(), map[string]bool{acey: true}, Defaults())
	if len(got) != 1 || got[0].Steam64 != acey {
		t.Fatalf("só a matilha: %+v", got)
	}
}

func TestFindLimits(t *testing.T) {
	m := match()
	// Cinco 3K do Zuza: só PerPlayer entram, os de nota maior.
	for r := 4; r <= 8; r++ {
		base := r * 10000
		m.Rounds = append(m.Rounds, Round{Num: r, StartTick: base, EndTick: base + 9000})
		m.Kills = append(m.Kills, k(base+100, r, zuza, "AWP", ns), k(base+200, r, zuza, "AWP"), k(base+300, r, zuza, "AWP"))
	}
	o := Defaults()
	got := Find(m, map[string]bool{zuza: true, acey: true}, o)
	per := map[string]int{}
	for _, mo := range got {
		per[mo.Steam64]++
	}
	if len(got) > o.PerMatch || per[zuza] != o.PerPlayer || per[acey] != 1 {
		t.Fatalf("limites: %v %+v", per, got)
	}
	for i := 1; i < len(got); i++ {
		if got[i].StartTick < got[i-1].StartTick {
			t.Fatal("os lances têm que vir na ordem da partida")
		}
	}
}

func TestScore(t *testing.T) {
	plain3 := []Kill{k(0, 1, zuza, "AK-47"), k(500, 1, zuza, "AK-47"), k(1000, 1, zuza, "AK-47")}
	if s := Score(plain3, 0, 64); s != 5 {
		t.Fatalf("3K simples vale 5, deu %v", s)
	}
	ace := append(plain3, k(1500, 1, zuza, "AK-47"), k(2000, 1, zuza, "AK-47"))
	if Score(ace, 0, 64) <= Score(plain3, 3, 64) {
		t.Fatal("ace tem que valer mais que 3K com clutch")
	}
	if Score([]Kill{k(0, 1, zuza, "AWP", ns, wall)}, 0, 64) < 4 {
		t.Fatal("noscope pela parede é lance")
	}
}

func TestMapTitle(t *testing.T) {
	for in, want := range map[string]string{"de_dust2": "Dust 2", "de_anubis": "Anubis", "cs_office": "Office", "de_thera": "Thera", "": ""} {
		if got := MapTitle(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestRestartDropsKnifeRound(t *testing.T) {
	m := Match{
		Rounds: []Round{{Num: 1, StartTick: 100, EndTick: 900}},
		Kills:  []Kill{{Tick: 200, Round: 1, Killer: "a", Victim: "b", Weapon: "Knife"}},
		Side:   map[int]map[string]string{1: {"a": "T"}},
	}
	restart(&m, 2) // round novo depois do 1: nada muda
	if len(m.Rounds) != 1 || len(m.Kills) != 1 {
		t.Fatalf("sem restart mexeu: %+v", m)
	}
	restart(&m, 1) // a contagem voltou para 1: o que veio antes era a faca
	if len(m.Rounds) != 0 || len(m.Kills) != 0 || len(m.Side) != 0 {
		t.Fatalf("restart não limpou: %+v", m)
	}
}

func TestFindSkipsKillsOutsideRound(t *testing.T) {
	var kills []Kill
	for i := range 3 {
		kills = append(kills, Kill{Tick: 100 + i*64, Round: 1, Killer: "a", Victim: "x", Weapon: "Knife"})
	}
	m := Match{TickRate: 64, Rounds: []Round{{Num: 1, StartTick: 5000, EndTick: 9000}}, Kills: kills}
	if got := Find(m, map[string]bool{"a": true}, Defaults()); len(got) != 0 {
		t.Fatalf("lance com janela invertida: %+v", got)
	}
}

func TestPartsMergeAndTrim(t *testing.T) {
	r := Round{Num: 1, StartTick: 0, EndTick: 100000}
	o := Defaults()
	o.Intro = 0
	// Duas kills a 5,5 s: rajadas separadas, mas os trechos quase encostam e se juntam.
	ks := []Kill{{Tick: 10000}, {Tick: 10000 + 352}}
	if ps := parts(ks, nil, r, 64, o); len(ps) != 1 || ps[0] != (Part{10000 - 192, 10352 + 128}) {
		t.Fatalf("juntar: %+v", ps)
	}
	// Muitas rajadas longe: passa de 30 s e os primeiros trechos saem.
	ks = nil
	for i := 0; i < 8; i++ {
		ks = append(ks, Kill{Tick: 10000 + i*2000})
	}
	ps := parts(ks, nil, r, 64, o)
	total := 0
	for _, p := range ps {
		total += p.EndTick - p.StartTick
	}
	if total > 30*64 || ps[len(ps)-1].EndTick != 10000+7*2000+128 {
		t.Fatalf("cortar: %d ticks %+v", total, ps)
	}
	o.Gap = 0
	if ps := parts(ks[:2], nil, r, 64, o); len(ps) != 1 {
		t.Fatalf("sem Gap é um trecho só: %+v", ps)
	}
}

func TestScoreDetails(t *testing.T) {
	base := []Kill{{Tick: 1000, Round: 5, Weapon: "AK-47"}, {Tick: 3000, Round: 5, Weapon: "AK-47"}}
	plain := Score(base, 0, 64)
	with := func(f func(k []Kill)) float64 {
		ks := append([]Kill(nil), base...)
		f(ks)
		return Score(ks, 0, 64)
	}
	if d := with(func(k []Kill) { k[0].Flick = 90 }) - plain; d != ptFlick {
		t.Errorf("flick: %v", d)
	}
	if d := with(func(k []Kill) { k[0].KillerPos, k[0].VictimPos = Vec{1, 1, 0}, Vec{2001, 1, 0} }) - plain; d != ptLong {
		t.Errorf("de longe: %v", d)
	}
	if d := with(func(k []Kill) { k[0].VictimEquip = 400 }) - plain; d != -ptEco {
		t.Errorf("eco: %v", d)
	}
	if d := with(func(k []Kill) { k[0].VictimEquip = 400; k[0].Round = 13; k[1].Round = 13 }) - plain; d != 0 {
		t.Errorf("pistol round não é eco: %v", d)
	}
	if d := with(func(k []Kill) { k[1].KillerHP = 7 }) - plain; d != ptLowHP {
		t.Errorf("no sufoco: %v", d)
	}
	burst := []Kill{{Tick: 1000}, {Tick: 1100}, {Tick: 1200}}
	slow := []Kill{{Tick: 1000}, {Tick: 1100}, {Tick: 1300 + 4*64}}
	if d := Score(burst, 0, 64) - Score(slow, 0, 64); d != ptBurst {
		t.Errorf("rajada: %v", d)
	}
}

func TestPartsStartAtTheFight(t *testing.T) {
	r := Round{Num: 1, StartTick: 0, EndTick: 100000}
	o := Defaults()
	o.Intro = 0
	kill := []Kill{{Tick: 10000}}
	cases := []struct {
		name  string
		shots []int
		start int
	}{
		{"sem tiro", nil, 10000 - 192},
		{"tiro 2 s antes", []int{5000, 10000 - 128, 10000 - 64}, 10000 - 128 - 64},
		{"one tap", []int{10000 - 6}, 10000 - 96},                     // nunca menos que 1,5 s antes
		{"spray longo", []int{10000 - 400, 10000 - 180}, 10000 - 192}, // nunca mais que 3 s antes
		{"tiro depois da kill", []int{10050}, 10000 - 192},
	}
	for _, c := range cases {
		ps := parts(kill, c.shots, r, 64, o)
		if len(ps) != 1 || ps[0].StartTick != c.start {
			t.Errorf("%s: %+v, queria começo em %d", c.name, ps, c.start)
		}
	}
	o.Intro = 1.5
	if ps := parts(kill, []int{10000 - 64}, r, 64, o); ps[0].StartTick != 10000-64-64-96 {
		t.Errorf("abertura: %+v", ps)
	}
}

func TestAnthemEnd(t *testing.T) {
	o := Defaults()
	kills := []Kill{{Tick: 10000}}
	r := Round{WonAt: 10000, EndTick: 10000 + 7*64, MVP: "me", Music: 108}
	if end, ok := anthemEnd(kills, "me", r, 64, o); !ok || end != 10000+6*64 {
		t.Fatalf("hino: %d %v", end, ok)
	}
	for name, rr := range map[string]Round{
		"música padrão":       {WonAt: 10000, EndTick: 10448, MVP: "me", Music: 1},
		"outro MVP":           {WonAt: 10000, EndTick: 10448, MVP: "outro", Music: 108},
		"round acabou depois": {WonAt: 10000 + 20*64, EndTick: 10000 + 27*64, MVP: "me", Music: 108},
	} {
		if _, ok := anthemEnd(kills, "me", rr, 64, o); ok {
			t.Errorf("%s: esticou", name)
		}
	}
	// Não passa do fim oficial do round.
	r.EndTick = 10000 + 4*64
	if end, _ := anthemEnd(kills, "me", r, 64, o); end != 10000+4*64-16 {
		t.Fatalf("passou do fim: %d", end)
	}
}
