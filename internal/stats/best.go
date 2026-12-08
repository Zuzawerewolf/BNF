package stats

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// BestWindow é quantas das últimas partidas da matilha entram no pódio de melhores partidas.
const BestWindow = 150

// BestMatch é a melhor partida recente de alguém, pelo Leetify Rating do jogador nela.
type BestMatch struct {
	PlayerID   string
	MatchID    string
	Rating     *float64
	At         time.Time
	Map        string
	DataSource string
	Outcome    string
	MyScore    int
	TheirScore int
}

// isWingman diz se a partida é de Wingman (2x2, "Braço Direito"). A API identifica pelo
// data_source "matchmaking_wingman"; vale também qualquer fonte que cite wingman.
func isWingman(source string) bool {
	return strings.Contains(strings.ToLower(source), "wingman")
}

// BestMatches olha as últimas `window` partidas únicas da matilha (por data, das mais novas),
// tira as de Wingman e devolve até n melhores pelo Leetify Rating, uma por pessoa: quem tem
// mais de uma partida boa entra só com a melhor. Empate no rating fica com a mais nova.
// O feed já vem sem as partidas marcadas como "tinha cheater".
func BestMatches(feed []FeedItem, window, n int) []BestMatch {
	if n <= 0 || window <= 0 {
		return nil
	}
	// Uma partida do feed é uma partida única; o feed pode trazer a mesma partida mais de uma vez
	// se os amigos viram placares diferentes, então a janela conta ids, não itens.
	items := slices.Clone(feed)
	slices.SortStableFunc(items, func(a, b FeedItem) int {
		return cmp.Or(b.At.Compare(a.At), strings.Compare(a.MatchID, b.MatchID))
	})
	inWindow := map[string]bool{}
	for _, it := range items {
		if !inWindow[it.MatchID] && len(inWindow) >= window {
			break
		}
		inWindow[it.MatchID] = true
	}
	best := map[string]BestMatch{}
	for _, it := range items {
		if !inWindow[it.MatchID] {
			continue
		}
		if isWingman(it.DataSource) {
			continue
		}
		for _, fp := range it.Players {
			if !ok(fp.Rating) {
				continue
			}
			cur, has := best[fp.ID]
			// Os itens vêm da mais nova para a mais velha: só troca se for estritamente melhor.
			if has && *fp.Rating <= *cur.Rating {
				continue
			}
			r := *fp.Rating
			best[fp.ID] = BestMatch{PlayerID: fp.ID, MatchID: it.MatchID, Rating: &r, At: it.At, Map: it.Map,
				DataSource: it.DataSource, Outcome: it.Outcome, MyScore: it.MyScore, TheirScore: it.TheirScore}
		}
	}
	out := make([]BestMatch, 0, len(best))
	for _, b := range best {
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b BestMatch) int {
		return cmp.Or(cmp.Compare(*b.Rating, *a.Rating), b.At.Compare(a.At), strings.Compare(a.PlayerID, b.PlayerID))
	})
	return out[:min(n, len(out))]
}

// BestMatches é o pódio de melhores partidas da home.
func (v *View) BestMatches(n int) []BestMatch { return BestMatches(v.Feed, BestWindow, n) }
