package stats

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// SquadMinMembers é o mínimo de membros da matilha jogando a mesma partida para ela entrar
// no pódio de melhores partidas da matilha. Cada um precisa ter ganho de Premier calculável,
// senão a média não seria "em conjunto".
const SquadMinMembers = 3

// SquadMaxGain é o teto do ganho de Premier de um membro numa partida do pódio: se alguém da
// matilha ganhou mais que isso (rank de volta depois de um tempo parado, calibração), a partida
// não conta para o ranking e não entra no pódio.
const SquadMaxGain = 1000.0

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
	// Team é o time da matilha na partida, todo mundo (View.SquadMatches): da partida completa
	// quando ela está no cache; sem ela, só os membros que jogaram.
	Team []SquadPlayer
}

// SquadPlayer é alguém do time da matilha numa partida do pódio.
type SquadPlayer struct {
	ID   string
	Name string
	// P é o membro da matilha (no ranking ou fora dele); nil para quem é de fora.
	P *Player
	// Ranked diz que é membro no ranking: só ele ganha link para o perfil.
	Ranked bool
	// Gain é o ganho de Premier na partida, quando HasGain.
	Gain    float64
	HasGain bool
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
// saiu do feed; o ganho vem de Player.PremierGains, calculado antes de tirá-la do perfil. Partida em que
// algum membro ganhou mais que SquadMaxGain fica de fora. Empate: mais membros, depois a mais nova.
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
		jump := false
		for pid := range a.seen {
			if g, has := gains[pid][id]; has {
				ms = append(ms, mg{pid, g})
				jump = jump || g > SquadMaxGain
			}
		}
		if jump || len(ms) < SquadMinMembers {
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

// SquadMatches é o pódio de melhores partidas da matilha, da home. Conta quem é da matilha,
// esteja ou não no ranking: o feed é montado de novo com quem está fora do ranking, porque
// v.Feed não o tem. Isso fica só aqui; o feed e as outras listas seguem sem ele.
func (v *View) SquadMatches(n int) []SquadMatch {
	feed := buildFeed(v, func(p *Player) []store.PlayerMatch { return p.Matches })
	var members []*Player
	for _, p := range v.Players {
		if !p.Guest {
			members = append(members, p)
		}
	}
	out := SquadMatches(feed, members, n)
	for i := range out {
		out[i].Team = v.squadTeam(out[i], feed)
	}
	return out
}

// squadTeam monta o time da matilha: com a partida completa, os jogadores do time em que está a
// maior parte dos membros (o adversário fica de fora); sem ela, os membros que jogaram. Membros
// primeiro, do maior ganho para o menor; depois quem é de fora, por kills.
func (v *View) squadTeam(sm SquadMatch, feed []FeedItem) []SquadPlayer {
	member := func(id string) *Player {
		if p := v.ByID[id]; p != nil && !p.Guest {
			return p
		}
		return nil
	}
	sp := func(id, name string) SquadPlayer {
		s := SquadPlayer{ID: id, Name: cmp.Or(name, "Jogador")}
		if p := member(id); p != nil {
			s.P, s.Name, s.Ranked = p, p.Name, !p.Unranked
			if g, has := p.PremierGains[sm.MatchID]; has {
				s.Gain, s.HasGain = g, true
			}
		}
		return s
	}
	kills := map[string]int{}
	var team []SquadPlayer
	if b, has := v.Boards[sm.MatchID]; has && len(b.Players) > 0 {
		count := map[int]int{}
		for _, id := range sm.Members {
			for _, bp := range b.Players {
				if bp.ID == id {
					count[bp.Team]++
				}
			}
		}
		best, bestN := 0, 0
		for t, c := range count {
			if c > bestN || (c == bestN && t < best) {
				best, bestN = t, c
			}
		}
		if bestN > 0 {
			for _, bp := range b.Players {
				if bp.Team == best {
					team = append(team, sp(bp.ID, bp.Name))
					kills[bp.ID] = bp.Kills
				}
			}
		}
	}
	if len(team) == 0 {
		// Sem a partida completa: o item do feed (um por lado) com mais membros do pódio.
		var side *FeedItem
		hits := -1
		for i := range feed {
			if feed[i].MatchID != sm.MatchID {
				continue
			}
			n := 0
			for _, fp := range feed[i].Players {
				if slices.Contains(sm.Members, fp.ID) {
					n++
				}
			}
			if n > hits {
				side, hits = &feed[i], n
			}
		}
		if side != nil {
			for _, fp := range side.Players {
				if member(fp.ID) != nil {
					team = append(team, sp(fp.ID, ""))
					kills[fp.ID] = fp.Kills
				}
			}
		}
	}
	rank := func(s SquadPlayer) int {
		switch {
		case s.P != nil && s.HasGain:
			return 0
		case s.P != nil:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(team, func(a, b SquadPlayer) int {
		if c := cmp.Compare(rank(a), rank(b)); c != 0 {
			return c
		}
		if a.HasGain && b.HasGain && a.Gain != b.Gain {
			return cmp.Compare(b.Gain, a.Gain)
		}
		return cmp.Or(cmp.Compare(kills[b.ID], kills[a.ID]), strings.Compare(a.ID, b.ID))
	})
	return team
}
