package stats

import (
	"math"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/pros"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// Regra: a comparação com os pros usa a nota da matilha sem os ajustes da BNF 1.2 (Score.Pre),
// porque a dos pros não tem bônus nem punição: é "a mesma conta".
func TestProsUsePreScore(t *testing.T) {
	now := time.Now()
	s := &store.Snapshot{
		ProList: []pros.Pro{{Nick: "rifler", Steam: "p2", Team: "MIBR", Rank: 18}},
		Pros:    map[string]*store.Entry{"p2": {Status: leetify.StatusOK, Profile: profileWith(80, 60), Matches: matches(9, 55), FetchedAt: now}},
	}
	final, pre := 90.0, 40.0
	me := &Player{ID: "m2", Name: "Rifle", Status: leetify.StatusOK, Profile: profileWith(62, 52), Matches: matches(10, 48),
		Score: &Score{Value: &final, Pre: pre, Adjusted: true}}
	v := &View{Players: []*Player{me}, ByID: map[string]*Player{"m2": me}}
	got := buildPros(v, s, now)
	if len(got) != 1 || got[0].P.ScoreValue() == nil {
		t.Fatalf("pro sem nota: %+v", got)
	}
	want := *got[0].P.ScoreValue() - pre
	if me.LikePro == nil || me.LikePro.Gap == nil || math.Abs(*me.LikePro.Gap-want) > 1e-9 {
		t.Errorf("diferença para o pro parecido: queria %v (nota sem ajustes), veio %+v", want, me.LikePro)
	}
	if *got[0].P.ScoreValue() >= pre && (me.NearPro == nil || math.Abs(*me.NearPro.Gap-want) > 1e-9 || me.AbovePros) {
		t.Errorf("nível: a nota sem ajustes (%v) fica abaixo do pro (%v); veio NearPro %+v, AbovePros %v", pre, *got[0].P.ScoreValue(), me.NearPro, me.AbovePros)
	}
}
