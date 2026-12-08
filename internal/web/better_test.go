package web

import (
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// O bônus de "melhor que a média" da Nota do Grupo conta as mesmas linhas que o perfil
// marca em "Números do Leetify" e "Nas partidas recentes".
func TestBetterBonusMatchesProfileLabels(t *testing.T) {
	v := stats.Build(fake.New(now).Snapshot(now), now)
	any := false
	for _, p := range v.Available() {
		d := playerData(pageData{V: v}, p)
		n := 0
		for _, l := range append(append([]statLine{}, d.Leetify...), d.Ours...) {
			if l.Cmp == "up" {
				n++
			}
		}
		if p.Score == nil || p.Score.Better != n {
			t.Errorf("%s: o perfil mostra %d linhas melhores que a média, a nota contou %+v", p.Name, n, p.Score)
		}
		any = any || n > 0
	}
	if !any {
		t.Error("os dados falsos deviam ter alguém melhor que a média")
	}
}
