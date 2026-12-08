package facts

import (
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/steam"
)

func TestFactsComeFromData(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	s := fake.New(now).Snapshot(now)
	s.Games = map[string][]steam.Game{fake.ID(2): {{AppID: 438100, Name: "VRChat", Minutes2W: 1200}, {AppID: 730, Minutes2W: 60}}}
	s.Inventory = map[string]steam.Inventory{fake.ID(3): {Knives: []steam.Item{{Name: "★ Karambit"}}, Premier: []int{1, 2, 3}, Veteran: 10}}
	v := stats.Build(s, now)
	list := All(v, now, func(m string) string { return m })
	keys := map[string]bool{}
	for _, f := range list {
		keys[strings.SplitN(f.Key, ":", 2)[0]] = true
		if txt := f.Plain(); strings.ContainsAny(txt, "{}") || strings.Contains(txt, "%!") {
			t.Errorf("texto quebrado: %q", txt)
		}
	}
	for _, k := range []string{"horas2w", "vrchat"} {
		if !keys[k] {
			t.Errorf("faltou o fato %q", k)
		}
	}
	for _, bad := range []string{"faca", "luva", "rico", "item_caro", "skins_total", "premier", "veterano", "kills_total"} {
		if keys[bad] {
			t.Errorf("fato de inventário ou seco não devia sair: %s", bad)
		}
	}
	a, b := Daily(list, now, 3), Daily(list, now.Add(time.Hour), 3)
	if len(a) != 3 || a[0].Key != b[0].Key || a[2].Key != b[2].Key {
		t.Error("os fatos do dia mudaram no mesmo dia")
	}
	if num(1234567.5, 1) != "1.234.567,5" {
		t.Errorf("num = %s", num(1234567.5, 1))
	}
}

func TestDailyMixesKinds(t *testing.T) {
	list := []Fact{{Key: "outro:a"}, {Key: "outro:b"}, {Key: "outro:c"}, {Key: "seq:a"}, {Key: "flash"}}
	got := Daily(list, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC), 3)
	kinds := map[string]bool{}
	for _, f := range got {
		k, _, _ := strings.Cut(f.Key, ":")
		kinds[k] = true
	}
	if len(kinds) != 3 {
		t.Fatalf("os três do dia têm que ser de tipos diferentes: %+v", got)
	}
}

func TestSteamFunFacts(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	s := fake.New(now).Snapshot(now)
	c := s.SteamStats[fake.ID(1)]
	c.Fun = map[string]int{"total_kills_knife": 120, "total_kills_negev": 900, "total_kills_ak47": 100, "total_broken_windows": 400}
	s.SteamStats[fake.ID(1)] = c
	v := stats.Build(s, now)
	keys := map[string]string{}
	for _, f := range All(v, now, func(m string) string { return m }) {
		k, _, _ := strings.Cut(f.Key, ":")
		keys[k] = f.Plain()
	}
	if !strings.Contains(keys["faca"], "120 na faca") || !strings.Contains(keys["arma"], "Negev") || !strings.Contains(keys["janela"], "400 janelas") {
		t.Fatalf("fatos da Steam: %v", keys)
	}
}
