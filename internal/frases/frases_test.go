package frases

import (
	"fmt"
	"strings"
	"testing"
	"unicode"
)

func TestGramatica(t *testing.T) {
	g := Default()
	for rule, opts := range g {
		if len(opts) == 0 {
			t.Errorf("%s sem opções", rule)
		}
		for _, o := range opts {
			for _, r := range Refs(o) {
				if len(g[r]) == 0 {
					t.Errorf("%s cita #%s#, que não existe", rule, r)
				}
			}
			for _, c := range o {
				if c > 0x2600 && !unicode.IsLetter(c) && c != '…' && c != '–' {
					t.Errorf("%s tem símbolo %q: nada de emoji", rule, c)
				}
			}
		}
	}
	need := map[string][]string{
		"win": {"{who}", "{map}", "{score}"}, "win_big": {"{map}", "{score}"}, "win_ot": {"{who}", "{map}", "{score}"},
		"win_close": {"{who}", "{map}", "{score}"}, "loss": {"{who}", "{map}", "{score}"}, "loss_big": {"{map}", "{score}"},
		"loss_ot": {"{who}", "{map}", "{score}"}, "loss_close": {"{who}", "{map}", "{score}"}, "tie": {"{who}", "{map}", "{score}"},
		"loss_streak": {"{n}", "{x}"}, "win_streak": {"{n}", "{x}"}, "ace": {"{n}", "{m}"}, "bomb": {"{n}", "{x}"},
		"premier_up": {"{n}", "{x}"}, "podium": {"{n}"},
	}
	for rule, marks := range need {
		for _, o := range g[rule] {
			for _, mk := range marks {
				if !strings.Contains(o, mk) {
					t.Errorf("%s: %q sem %s", rule, o, mk)
				}
			}
		}
		for i := range 50 {
			s := Gen(rule, fmt.Sprint(i))
			if strings.Contains(s, "#") {
				t.Errorf("%s ficou com regra sem trocar: %q", rule, s)
			}
		}
	}
}

func TestGenEstavelEVaria(t *testing.T) {
	if Gen("loss", "abc") != Gen("loss", "abc") {
		t.Fatal("mesma chave deu frase diferente")
	}
	seen := map[string]bool{}
	for i := range 40 {
		seen[Gen("loss", fmt.Sprint(i))] = true
	}
	if len(seen) < 8 {
		t.Fatalf("pouca variedade: %d", len(seen))
	}
	if got := (Grammar{"a": {"#b.cap#!"}, "b": {"rabo"}}).Gen("a", "x"); got != "Rabo!" {
		t.Fatalf("cap: %q", got)
	}
}

func TestDerrotaNaoComemora(t *testing.T) {
	g := Default()
	for _, rule := range []string{"loss", "loss_big", "loss_ot", "loss_close", "loss_streak"} {
		for _, o := range g[rule] {
			for _, bad := range []string{"#hype#", "#uivo#", "GG", "#cs_win#"} {
				if strings.Contains(o, bad) {
					t.Errorf("%s comemora: %q", rule, o)
				}
			}
		}
	}
}
