package highlight

import (
	"strings"
	"testing"
)

func catalogMatch() Match {
	return Match{
		Map: "de_mirage", TickRate: 64,
		Names:  map[string]string{"a": "Ana", "b": "Bia", "x": "Inimigo"},
		Rounds: []Round{{Num: 3, StartTick: 1000, EndTick: 9000}},
		Kills: []Kill{
			{Tick: 2000, Round: 3, Killer: "a", Victim: "x", Weapon: "AK-47"},
			{Tick: 2100, Round: 3, Killer: "a", Victim: "x", Weapon: "AK-47"},
			{Tick: 3000, Round: 3, Killer: "a", Victim: "b", Weapon: "AWP", Teamkill: true},
			{Tick: 4000, Round: 3, Killer: "b", Victim: "b", Weapon: "HE Grenade"},
		},
		Flashes: []Flash{
			{Tick: 5000, Round: 3, Thrower: "b", Victim: "a", Secs: 3.2},
			{Tick: 5001, Round: 3, Thrower: "b", Victim: "b", Secs: 1},   // a mesma flash, nela mesma
			{Tick: 6000, Round: 3, Thrower: "a", Victim: "a", Secs: 2},   // se cegou pouco: fica fora
			{Tick: 7000, Round: 3, Thrower: "a", Victim: "a", Secs: 4.5}, // se cegou de verdade
		},
	}
}

func TestCatalog(t *testing.T) {
	m := catalogMatch()
	pack := map[string]bool{"a": true, "b": true}
	all := Catalog(m, pack, Defaults())
	var titles []string
	fails := 0
	for _, mo := range all {
		titles = append(titles, mo.Title)
		if mo.Kind == KindFail {
			fails++
			if len(mo.Kills) == 0 || len(mo.Parts) != 1 {
				t.Fatalf("vacilo sem kill de âncora ou trecho: %+v", mo)
			}
		}
	}
	got := strings.Join(titles, " | ")
	for _, want := range []string{"Mirage AK-47 2K", "Mirage Matou o aliado Bia de AWP", "Mirage Se explodiu com a própria HE",
		"Mirage Bang em aliado: Ana cego por 3,2 s", "Mirage Se cegou com a própria flash (4,5 s)"} {
		if !strings.Contains(got, want) {
			t.Errorf("faltou %q em %s", want, got)
		}
	}
	if fails != 4 {
		t.Errorf("vacilos = %d, quero 4: %s", fails, got)
	}
	for i := 1; i < len(all); i++ {
		if all[i].StartTick < all[i-1].StartTick {
			t.Fatal("catálogo fora da ordem da partida")
		}
	}
	// O 2K seco não sai sozinho (nota baixa), mas está no catálogo.
	if len(Find(m, pack, Defaults())) != 0 {
		t.Error("o Find não devia escolher o 2K seco")
	}
}

func TestBangFollowsVictim(t *testing.T) {
	for _, mo := range Fails(catalogMatch(), map[string]bool{"a": true, "b": true}, Defaults()) {
		if strings.Contains(mo.Title, "Bang em aliado") {
			if mo.Steam64 != "b" || mo.Cam() != "a" {
				t.Fatalf("o bang é de quem jogou e a câmera fica em quem cegou: %+v", mo)
			}
			if mo.Key("partida") == "" {
				t.Fatal("sem chave")
			}
			return
		}
	}
	t.Fatal("bang em aliado não apareceu")
}

func TestFailsOnlyPack(t *testing.T) {
	if got := Fails(catalogMatch(), map[string]bool{"x": true}, Defaults()); len(got) != 0 {
		t.Fatalf("vacilo de quem não é da matilha: %+v", got)
	}
}
