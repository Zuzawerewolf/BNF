package web

import "github.com/Zuzawerewolf/BNF/internal/stats"

// BestWindow é quantas partidas recentes o pódio de melhores partidas olha, para o texto da home.
func (d pageData) BestWindow() int { return stats.BestWindow }

// SquadMin é o mínimo de membros da matilha numa partida para ela entrar nas melhores partidas da matilha.
func (d pageData) SquadMin() int { return stats.SquadMinMembers }

// bestPodium pega as n melhores partidas recentes de quem tem perfil no Leetify.
// Quem está sem dados não tem Premier nem avatar do pódio, então fica de fora, e quem está
// fora do ranking também.
func bestPodium(v *stats.View, n int) []stats.BestMatch {
	var out []stats.BestMatch
	for _, b := range v.BestMatches(len(v.Players)) {
		if p := v.ByID[b.PlayerID]; p != nil && p.Available() && !p.Unranked {
			out = append(out, b)
			if len(out) == n {
				break
			}
		}
	}
	return out
}

// SquadMaxGain é o ganho de Premier de um membro acima do qual a partida sai das melhores partidas.
func (d pageData) SquadMaxGain() int { return int(stats.SquadMaxGain) }

// fallenPod liga o evento temporário do pódio da Nota do Grupo na home: o FalleN em 1º, com nota
// 100 e o título "3x Campeão do Major", e a matilha uma posição abaixo (só aparecem dois). A matilha
// pediu para tirar em 18/12/2026: false é o pódio de sempre. Não mexe em ranking nenhum.
const fallenPod = false

// FallenPod diz se o pódio da Nota do Grupo mostra o FalleN em 1º.
func (pageData) FallenPod() bool { return fallenPod }
