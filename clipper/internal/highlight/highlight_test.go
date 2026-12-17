package highlight

import (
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
	if four.StartTick != 2000-4*64 || four.EndTick != 2600+int(2.5*64) {
		t.Fatalf("janela do 4K: %d..%d", four.StartTick, four.EndTick)
	}
	if clutch.Clutch != 3 || !strings.Contains(clutch.Title, "1V3 Clutch") || !strings.Contains(clutch.Title, "Wallbang") {
		t.Fatalf("clutch: %+v", clutch)
	}
	// O clutch passa de 30 s: fica com o fim.
	if clutch.EndTick-clutch.StartTick != 30*64 || clutch.EndTick != 16500+int(2.5*64) {
		t.Fatalf("janela do clutch: %d..%d", clutch.StartTick, clutch.EndTick)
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
