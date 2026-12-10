package web

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/mix"
)

// Telas iniciais do Mix e do Overwatch: o lobby em destaque, a lista do que já passou
// e os casos encerrados recentes. O template só desenha.

// liveMix é o lobby que ainda está valendo, pronto para o cartão em destaque de /mix.
type liveMix struct {
	M      *mix.Mix
	L      lobbyView
	When   string
	People []lobbySlot // quem está na lista, antes do sorteio
	Filled int
	Total  int
	Pct    int
	Hint   string // vazio em jogo: o template escreve a dica do placar, com o comando
}

// mixLive diz se o mix ainda está rolando: lista aberta, capitães escolhendo ou times
// prontos, sem campeão e dentro do prazo (o mesmo que tira o lobby vencido). Torneio já com
// algum jogo anotado não expira, então ele sai do destaque com o fim de Mix.Active.
func mixLive(m mix.Mix, now time.Time) bool {
	switch m.State {
	case mix.StateOpen, mix.StateDraft, mix.StateClosed:
	default:
		return false
	}
	if m.Champion() >= 0 || m.Expired(now) {
		return false
	}
	if slices.ContainsFunc(m.Games, mix.Game.Played) {
		return m.Active(now)
	}
	return true
}

// LiveMixes são os lobbies em destaque no topo de /mix, do mais novo para o mais velho.
func (d pageData) LiveMixes() []liveMix {
	var out []liveMix
	for i := range d.Mixes {
		m := &d.Mixes[i]
		if !mixLive(*m, d.Now) {
			continue
		}
		lm := liveMix{M: m, L: lobbyOf(m, d), Total: 2 * m.Size}
		if !m.At.IsZero() {
			lm.When = mixWhen(m.At)
		} else {
			lm.When = "aberto em " + dateTime(m.CreatedAt)
		}
		if lm.L.Open {
			for j := range m.Players {
				lm.People = append(lm.People, d.lobbySlot(j+1, &m.Players[j], false))
			}
			lm.Filled = min(len(m.Players), lm.Total)
			lm.Pct = lm.Filled * 100 / max(1, lm.Total)
		}
		switch {
		case lm.L.Open:
			lm.Hint = "Pra entrar, toque em Tô dentro no cartão do mix no grupo."
		case lm.L.Draft:
			lm.Hint = "Os capitães escolhem os times pelos botões do cartão no grupo."
		case lm.L.Veto != nil && lm.L.Veto.Live:
			lm.Hint = "Os capitães vetam os mapas pelos botões do cartão no grupo."
		}
		out = append(out, lm)
	}
	return out
}

// PastMixes são os mixes que não estão em destaque, para a lista de baixo.
func (d pageData) PastMixes() []mix.Mix {
	var out []mix.Mix
	for _, m := range d.Mixes {
		if !mixLive(m, d.Now) {
			out = append(out, m)
		}
	}
	return out
}

// mixWhen é o horário marcado com a data por extenso ("quarta (09/12) às 21h30"):
// a página fica em cache, então nada de "hoje".
func mixWhen(at time.Time) string {
	s := MixTimeLabel(at, time.Time{})
	if mi := at.In(brt).Minute(); mi != 0 {
		s += fmt.Sprintf("%02d", mi)
	}
	return s
}

// MixGrace é a folga do lobby sem placar depois do horário marcado (mix.LateGrace), por extenso.
func (pageData) MixGrace() string {
	h := int(mix.LateGrace.Hours())
	if h == 1 {
		return "1 hora"
	}
	return fmt.Sprintf("%d horas", h)
}

// BotHandle é o @ do bot, tirado do link, para dizer aonde o botão leva.
func (d pageData) BotHandle() string {
	name, ok := strings.CutPrefix(d.BotLink, "https://t.me/")
	if !ok {
		return ""
	}
	name, _, _ = strings.Cut(name, "?")
	return "@" + name
}

// owRecent é quantos casos encerrados aparecem em cartão; os mais velhos ficam recolhidos.
const owRecent = 6

// RecentClosed são os casos encerrados mais recentes, pela data em que fecharam.
func (d pageData) RecentClosed() []owCase {
	c := d.closedByDate()
	return c[:min(len(c), owRecent)]
}

// OlderClosed é o resto dos encerrados, para o "ver mais".
func (d pageData) OlderClosed() []owCase {
	c := d.closedByDate()
	if len(c) <= owRecent {
		return nil
	}
	return c[owRecent:]
}

func (d pageData) closedByDate() []owCase {
	c := d.ClosedCases()
	slices.SortStableFunc(c, func(a, b owCase) int { return b.ClosedAt.Compare(a.ClosedAt) })
	return c
}
