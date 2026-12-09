package stats

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
)

// SquadMinMembers é o mínimo de membros da matilha jogando a mesma partida para ela entrar
// no pódio de melhores partidas da matilha. Cada um precisa ter ganho de Premier calculável,
// senão a média não seria "em conjunto".
const SquadMinMembers = 3

// SquadMatch é uma partida de Premier jogada por pelo menos SquadMinMembers da matilha,
// com a média dos pontos de Premier que eles ganharam (ou perderam) nela.
type SquadMatch struct {
	MatchID    string
	At         time.Time
	Map        string
	Outcome    string
	MyScore    int
	TheirScore int
	Members    []string // ids de quem jogou e tem ganho calculável, na ordem do maior ganho
	Gain       float64  // média dos ganhos de Premier dos membros
}

// premierRanks devolve o Premier depois de cada partida Premier recente, da mais antiga para
// a mais nova. Conta partida de matchmaking com rank_type 11 (ou sem rank_type, como premierPeak);
// partida sem rank (colocação ainda não fechada) fica de fora.
func premierRanks(p *leetify.Profile) (ids []string, ranks []float64) {
	type pm struct {
		id   string
		at   time.Time
		rank float64
	}
	var ms []pm
	for _, m := range p.RecentMatches {
		if m.DataSource != "matchmaking" || (m.RankType != nil && *m.RankType != premierRankType) || !ok(m.Rank) || *m.Rank <= 0 {
			continue
		}
		at, err := time.Parse(time.RFC3339, m.FinishedAt)
		if err != nil {
			continue
		}
		ms = append(ms, pm{m.ID, at, *m.Rank})
	}
	slices.SortStableFunc(ms, func(a, b pm) int { return cmp.Or(a.at.Compare(b.at), strings.Compare(a.id, b.id)) })
	for _, m := range ms {
		ids, ranks = append(ids, m.id), append(ranks, m.rank)
	}
	return ids, ranks
}

// PremierGains diz quantos pontos de Premier o jogador ganhou em cada partida: o rank depois dela
// menos o rank depois da partida Premier anterior. A primeira partida da lista não tem anterior
// e fica sem ganho. O Leetify não guarda o ganho; a conta é nossa.
func PremierGains(p *leetify.Profile) map[string]float64 {
	out := map[string]float64{}
	if p == nil {
		return out
	}
	ids, ranks := premierRanks(p)
	for i := 1; i < len(ids); i++ {
		out[ids[i]] = ranks[i] - ranks[i-1]
	}
	return out
}

// SquadMatches devolve as n partidas de Premier com maior média de ganho de pontos entre os
// membros da matilha que jogaram (mínimo SquadMinMembers com dado). Partida de cheater já
// saiu do feed; o ganho vem de Player.PremierGains, calculado antes de tirá-la do perfil. Empate: mais membros, depois a mais nova.
func SquadMatches(feed []FeedItem, players []*Player, n int) []SquadMatch {
	if n <= 0 {
		return nil
	}
	gains := map[string]map[string]float64{} // jogador -> partida -> ganho
	for _, p := range players {
		gains[p.ID] = p.PremierGains
	}
	// A mesma partida pode vir mais de uma vez no feed (placares vistos por cada um): junta pelo id,
	// com o item que tem mais gente como referência.
	type acc struct {
		it   FeedItem
		seen map[string]bool
	}
	byID := map[string]*acc{}
	for _, it := range feed {
		a := byID[it.MatchID]
		if a == nil {
			a = &acc{it: it, seen: map[string]bool{}}
			byID[it.MatchID] = a
		} else if len(it.Players) > len(a.it.Players) {
			a.it = it
		}
		for _, fp := range it.Players {
			a.seen[fp.ID] = true
		}
	}
	var out []SquadMatch
	for id, a := range byID {
		if isWingman(a.it.DataSource) {
			continue
		}
		type mg struct {
			id string
			g  float64
		}
		var ms []mg
		for pid := range a.seen {
			if g, has := gains[pid][id]; has {
				ms = append(ms, mg{pid, g})
			}
		}
		if len(ms) < SquadMinMembers {
			continue
		}
		slices.SortFunc(ms, func(x, y mg) int { return cmp.Or(cmp.Compare(y.g, x.g), strings.Compare(x.id, y.id)) })
		sum := 0.0
		sm := SquadMatch{MatchID: id, At: a.it.At, Map: a.it.Map, Outcome: a.it.Outcome, MyScore: a.it.MyScore, TheirScore: a.it.TheirScore}
		for _, m := range ms {
			sum += m.g
			sm.Members = append(sm.Members, m.id)
		}
		sm.Gain = sum / float64(len(ms))
		out = append(out, sm)
	}
	slices.SortFunc(out, func(a, b SquadMatch) int {
		return cmp.Or(cmp.Compare(b.Gain, a.Gain), cmp.Compare(len(b.Members), len(a.Members)), b.At.Compare(a.At), strings.Compare(a.MatchID, b.MatchID))
	})
	return out[:min(n, len(out))]
}

// SquadMatches é o pódio de melhores partidas da matilha, da home.
// Quem está fora do ranking não conta como membro.
func (v *View) SquadMatches(n int) []SquadMatch { return SquadMatches(v.Feed, v.Ranked(), n) }
