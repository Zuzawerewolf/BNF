package web

import (
	"fmt"
	"html/template"
	"strings"

	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// Selos e textos da BNF 1.2 na Nota do Grupo: punição e bônus temporários ao lado do nome
// (home, /ranks e perfil) e a explicação dos ajustes no card da nota do perfil.

// notaRules são as constantes da BNF 1.2 para a página /nota, para o texto nunca sair da conta.
type notaRules struct {
	PunishKills, PunishMatches    int
	PunishMinRounds, PunishTopN   int
	PunishPoints                  string
	Rating4Min, Rating4Bonus      string
	RankTopN                      int
	RankTopBonus, RankTopEx4      string
	NoTopRankings, ZeroRankings   []string
	PunishHoldMin, Rating4SettleH int
}

func rules() notaRules {
	r := notaRules{
		PunishKills: stats.PunishKills, PunishMatches: stats.PunishMatches, PunishMinRounds: stats.PunishMinRounds,
		PunishTopN:   stats.PunishTopN,
		PunishPoints: fixed(stats.PunishPoints, 1), Rating4Min: fmt.Sprintf("%.1f", stats.Rating4Min),
		Rating4Bonus: fixed(stats.Rating4Bonus, 1), RankTopN: stats.RankTopN, RankTopBonus: fixed(stats.RankTopBonus, 1),
		RankTopEx4: fixed(4*stats.RankTopBonus, 1), PunishHoldMin: int(stats.PunishHold.Minutes()),
		Rating4SettleH: int(stats.Rating4Settle.Hours()),
	}
	for _, defs := range [][]stats.RankingDef{stats.Rankings, stats.SteamRankings} {
		for _, d := range defs {
			if stats.NoTopBonus[d.ID] {
				r.NoTopRankings = append(r.NoTopRankings, d.Title)
			}
			if stats.ZeroIsNone[d.ID] {
				r.ZeroRankings = append(r.ZeroRankings, d.Title)
			}
		}
	}
	return r
}

func init() {
	funcs["bnf"] = func() string { return stats.Version }
	funcs["rules"] = rules
	funcs["nadj"] = notaBadges
}

func partidas(n int) string {
	if n == 1 {
		return "1 partida"
	}
	return fmt.Sprintf("%d partidas", n)
}

// notaBadges são os selos de punição e de bônus temporário. O bônus permanente não tem selo.
func notaBadges(p *stats.Player) template.HTML {
	if p == nil || p.Score == nil || p.Score.Value == nil {
		return ""
	}
	s := p.Score
	var b strings.Builder
	if pu := s.Punish; pu != nil {
		falta := "faltam"
		if pu.Left == 1 {
			falta = "falta"
		}
		vis := []string{"−" + fixed(stats.PunishPoints, 1), falta + " " + partidas(pu.Left)}
		why := fmt.Sprintf("Punição temporária da Nota do Grupo: −%s pontos por fazer %d %s em %d rounds em %s (%s). Só pune partida 5x5 (fora do Wingman) com %d rounds ou mais. %s %s para acabar.",
			fixed(stats.PunishPoints, 1), pu.Kills, plural(pu.Kills, "kill", "kills"), pu.Rounds, MapName(pu.Map), dateTime(pu.At),
			stats.PunishMinRounds, strings.ToUpper(falta[:1])+falta[1:], partidas(pu.Left))
		badge(&b, "down", why, vis)
	}
	if n := len(s.Tops); n > 0 {
		vis := []string{"+" + fixed(s.TopBonus, 1), fmt.Sprintf("TOP %d em %s", stats.RankTopN, rankingsN(n)),
			fmt.Sprintf("enquanto estiver no TOP %d", stats.RankTopN)}
		names := make([]string, len(s.Tops))
		for i, t := range s.Tops {
			names[i] = fmt.Sprintf("%s (%dº)", t.Title, t.Pos)
		}
		why := fmt.Sprintf("Bônus temporário da Nota do Grupo: +%s por ranking em que está no TOP %d: %s. Vale enquanto estiver no TOP %d.",
			fixed(stats.RankTopBonus, 1), stats.RankTopN, strings.Join(names, ", "), stats.RankTopN)
		badge(&b, "up", why, vis)
	}
	if b.Len() == 0 {
		return ""
	}
	return template.HTML(`<span class="nadjs">` + b.String() + `</span>`)
}

// badge escreve um selo. Cada pedaço do texto visível fica inteiro numa linha: no espaço
// apertado do pódio a quebra só acontece entre os pedaços, nunca no meio de "TOP 5".
func badge(b *strings.Builder, cls, why string, vis []string) {
	why = template.HTMLEscapeString(why)
	fmt.Fprintf(b, `<span class="nadj %s" role="img" title="%s" aria-label="%s">`, cls, why, why)
	for i, v := range vis {
		if i > 0 {
			b.WriteString(" · ")
		}
		fmt.Fprintf(b, `<span class="nadj-s">%s</span>`, template.HTMLEscapeString(v))
	}
	b.WriteString(`</span>`)
}

func rankingsN(n int) string {
	return fmt.Sprintf("%d %s", n, plural(n, "ranking", "rankings"))
}
