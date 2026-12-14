package stats

import (
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
)

// Regra: a punição só vale no TOP PunishTopN da Nota do Grupo, com a posição pela nota sem a
// punição (empate divide a posição). Fora do TOP, ou fora do ranking, não há punição. Aqui o TOP é
// 2 para caber em poucos jogadores.
func TestPunishOnlyInsideTheTop(t *testing.T) {
	type row struct {
		id       string
		pre      float64
		unranked bool
	}
	rows := []row{{"a", 80, false}, {"b", 70, false}, {"c", 70, false}, {"d", 60, false}, {"fora", 90, true}}
	v := &View{ByID: map[string]*Player{}}
	for _, r := range rows {
		p := &Player{ID: r.id, Name: r.id, Status: leetify.StatusOK, Profile: &leetify.Profile{}, Unranked: r.unranked,
			Score: &Score{Pre: r.pre, Adjusted: true, Punish: &Punish{MatchID: "ruim", Left: 3}}}
		v.Players = append(v.Players, p)
		v.ByID[r.id] = p
	}
	// O bônus conta na posição: com +15, o "d" (60) passa o "b" e o "c" (70) e fica em 2º.
	v.ByID["d"].Score.TopBonus = 15
	punishTop(v, 2)
	want := map[string]bool{"a": true, "d": true, "b": false, "c": false, "fora": false}
	for id, punished := range want {
		if got := v.ByID[id].Score.Punish != nil; got != punished {
			t.Errorf("%s: punido = %v, queria %v", id, got, punished)
		}
	}

	// Empate na fronteira divide a posição: "b" e "c" empatam em 2º e os dois ficam punidos.
	for _, p := range v.Players {
		p.Score.Punish, p.Score.TopBonus = &Punish{MatchID: "ruim", Left: 3}, 0
	}
	punishTop(v, 2)
	for id, punished := range map[string]bool{"a": true, "b": true, "c": true, "d": false} {
		if got := v.ByID[id].Score.Punish != nil; got != punished {
			t.Errorf("empate: %s punido = %v, queria %v", id, got, punished)
		}
	}
}
