package bot

import (
	"math/rand/v2"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/facts"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

// renderFact põe o nome de quem é da matilha em negrito.
func renderFact(f facts.Fact) string {
	var sb strings.Builder
	for _, p := range f.Parts {
		if p.ID != "" {
			sb.WriteString("<b>" + esc(p.Text) + "</b>")
		} else {
			sb.WriteString(esc(p.Text))
		}
	}
	return sb.String()
}

// factText sorteia um fun fact, sem repetir o último que saiu.
func (b *Bot) factText(v *stats.View) string {
	list := facts.Daily(facts.All(v, time.Now(), web.MapName), time.Now(), 10)
	b.mu.Lock()
	last := b.lastFact
	b.mu.Unlock()
	f, ok := facts.Pick(list, rand.IntN, last)
	if !ok {
		return "💡 Ainda não tenho número suficiente pra um fun fact. Tenta mais tarde."
	}
	b.mu.Lock()
	b.lastFact = f.Key
	b.mu.Unlock()
	return f.Emoji + " <b>Fun fact</b>\n" + renderFact(f)
}
