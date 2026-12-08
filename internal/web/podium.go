package web

import "github.com/Zuzawerewolf/BNF/internal/stats"

// BestWindow é quantas partidas recentes o pódio de melhores partidas olha, para o texto da home.
func (d pageData) BestWindow() int { return stats.BestWindow }

// bestPodium pega as n melhores partidas recentes de quem tem perfil no Leetify.
// Quem está sem dados não tem Premier nem avatar do pódio, então fica de fora.
func bestPodium(v *stats.View, n int) []stats.BestMatch {
	var out []stats.BestMatch
	for _, b := range v.BestMatches(len(v.Players)) {
		if p := v.ByID[b.PlayerID]; p != nil && p.Available() {
			out = append(out, b)
			if len(out) == n {
				break
			}
		}
	}
	return out
}
