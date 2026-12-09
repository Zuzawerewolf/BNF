package bot

import (
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// Regra: no sorteio do mix, quem está fora do ranking entra com a própria nota, não com a
// mediana, e não puxa a mediana de quem não tem nota. Os ranks continuam sem ele.
func TestMixRatingForaDoRanking(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	snap := fake.New(now).Snapshot(now)
	for i := range snap.Friends {
		if snap.Friends[i].Steam64ID == fake.ID(1) {
			snap.Friends[i].ForaDoRanking = true
		}
	}
	v := stats.Build(snap, now)
	a := v.ByID[fake.ID(1)]
	if a.ScoreValue() == nil {
		t.Fatal("Alfa fora do ranking devia ter nota própria")
	}
	if got := rating(v, a.ID); got != *a.ScoreValue() {
		t.Errorf("mix com o Alfa: %v, queria a nota dele %v", got, *a.ScoreValue())
	}
	// A mediana (de quem não tem nota) é só da matilha ranqueada.
	var ranked []float64
	for _, p := range v.Ranked() {
		if s := p.ScoreValue(); s != nil {
			ranked = append(ranked, *s)
		}
	}
	median := rating(v, "76561198000099999")
	found := false
	for _, x := range ranked {
		found = found || x == median
	}
	if !found || median == *a.ScoreValue() {
		t.Errorf("mediana %v devia sair só das notas ranqueadas %v", median, ranked)
	}
	for _, r := range v.Rankings {
		for _, e := range r.Entries {
			if e.ID == a.ID {
				t.Errorf("Alfa apareceu no rank %s", r.Def.ID)
			}
		}
	}
}
