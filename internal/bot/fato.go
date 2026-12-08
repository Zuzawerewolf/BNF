package bot

import (
	"fmt"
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
	list := facts.Daily(facts.All(v, time.Now(), web.MapName), time.Now(), 3)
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
	return "💡 <b>Fun fact</b>\n" + renderFact(f)
}

// skinsText é o top 5 de inventário mais valioso, com a skin mais cara de cada um.
func skinsText(v *stats.View, site string) string {
	g := v.Skins
	if g == nil {
		return "Ainda não li os inventários. Volta daqui a pouco."
	}
	var sb strings.Builder
	sb.WriteString("💰 <b>Skins da matilha</b>\n")
	for i, p := range g.Richest[:min(5, len(g.Richest))] {
		pos := fmt.Sprintf("%d.", i+1)
		if i < 3 {
			pos = medal(i)
		}
		fmt.Fprintf(&sb, "%s <b>%s</b> · R$ %s", pos, esc(p.Name), reais(p.Wealth.BRL))
		if len(p.Wealth.Top) > 0 {
			fmt.Fprintf(&sb, " · %s", esc(p.Wealth.Top[0].Name))
		}
		sb.WriteString("\n")
	}
	fmt.Fprintf(&sb, "\nA matilha toda: R$ %s em %d skins. Preço de mercado na Skinport.\n%s/skins", reais(g.BRL), g.Skins, site)
	return sb.String()
}

// reais escreve 12345.6 como 12.346.
func reais(v float64) string {
	s := fmt.Sprintf("%d", int(v+0.5))
	var out strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out.WriteByte('.')
		}
		out.WriteRune(r)
	}
	return out.String()
}
