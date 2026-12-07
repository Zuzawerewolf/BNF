package web

import (
	"fmt"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// clipPerson é quem tem clip na página, com a conta que os filtros mostram.
type clipPerson struct {
	*stats.Player
	N int
}

// clipKind é um tipo de jogada que aparece em pelo menos um clip, com quantos clips têm essa marca.
type clipKind struct {
	ID, Label string
	N         int
}

// clipDur mostra a duração como m:ss.
func clipDur(sec int) string {
	if sec < 0 {
		sec = 0
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

// clipDay mostra o dia como DD/MM/AAAA, no horário de Brasília.
func clipDay(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.In(brt).Format("02/01/2006")
}

// clipBadges devolve os nomes das jogadas do clip, na ordem dos filtros.
func clipBadges(c allstar.Clip) []string {
	var out []string
	have := strings.Fields(allstar.JoinTags(c.Title, c.Tags))
	for _, spec := range allstar.TagOrder {
		if allstar.HasTag(have, spec.ID) {
			out = append(out, spec.Label)
		}
	}
	return out
}
