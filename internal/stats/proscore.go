package stats

import (
	"math"
	"slices"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// Conta de uma partida ou de um perfil público, com a mesma régua da Nota do Grupo.
// Não entra no ranking da matilha: falta o histórico que a fórmula soma, e o
// jogador não está na lista.

const (
	// MatchGaps é o que a conta de uma partida deixa de fora de propósito.
	MatchGaps = "Premier, Premier Peak, Aim, Utility, Positioning, sequência e winrate de carreira ficam de fora. A fórmula pede isso do perfil, e este mapa não traz. Flashbangs Leading to Kill também fica de fora: a partida manda uma contagem, a régua é a do perfil, e as duas medidas não se misturam. Patente por mapa, FACEIT Elo e tempo de jogo também ficam de fora, porque a partida não traz. Sem o total de partidas do Leetify não tem bônus de volume. Os 30 pontos de quem está sem Premier, os 700 de Elo de quem não tem FACEIT e o bônus de “melhor que a média” também não entram. Essa conta é do mapa, e isso é da Nota do Grupo."
	// ProfileGaps é o que uma consulta só do perfil não alcança.
	ProfileGaps = "HLTV Rating e Multikills ficam de fora. A fórmula soma as partidas, e aqui a consulta é só a do perfil. O tempo de jogo também fica de fora, porque vem da Steam da matilha, e o bônus de “melhor que a média” não entra, porque compara com a matilha. O resto é a fórmula da matilha, com o bônus de volume, os 700 de Elo de quem não tem FACEIT e os 30 pontos a menos de quem está sem Premier."
)

// MatchNote é a conta de um jogador dentro de uma partida do Leetify.
type MatchNote struct {
	Name   string
	Steam  string
	Team   int
	Kills  int
	Deaths int
	Score  *Score
}

// ScoreMatch monta a conta de cada jogador com o que /v2/matches traz daquele mapa.
// A nota sai das mesmas réguas; Premier e os ratings de perfil ficam sem dado.
func ScoreMatch(m *leetify.Match) []MatchNote {
	if m == nil {
		return nil
	}
	out := make([]MatchNote, 0, len(m.Stats))
	for _, s := range m.Stats {
		pm := store.PlayerMatch{
			Rounds:  nint(s.RoundsCount),
			Kills:   nint(s.TotalKills),
			Deaths:  nint(s.TotalDeaths),
			Multi1k: nint(s.Multi1k),
			Multi2k: nint(s.Multi2k),
			Multi3k: nint(s.Multi3k),
			Multi4k: nint(s.Multi4k),
			Multi5k: nint(s.Multi5k),
		}
		p := &Player{
			ID:   s.Steam64ID,
			Name: s.Name,
			Profile: &leetify.Profile{
				TotalMatches: 0,
				Ranks:        leetify.Ranks{Leetify: s.LeetifyRating},
				Stats: leetify.Stats{
					AccuracyHead:                   pct100(s.AccuracyHead),
					ReactionTimeMs:                 reactionMS(s.ReactionTime),
					Preaim:                         s.Preaim,
					SprayAccuracy:                  pct100(s.SprayAccuracy),
					CounterStrafingGoodShotsRatio:  pct100(s.CounterStrafingShotsGoodRatio),
					TradeKillsSuccessPercentage:    tradePct(s),
					FlashbangHitFriendPerFlashbang: flashFriend(s),
				},
			},
			Matches: []store.PlayerMatch{pm},
		}
		sc := scoreOne(p, false, 0)
		sc.LowData = false
		out = append(out, MatchNote{
			Name: s.Name, Steam: s.Steam64ID, Team: int(s.InitialTeamNumber),
			Kills: pm.Kills, Deaths: pm.Deaths, Score: sc,
		})
	}
	slices.SortStableFunc(out, func(a, b MatchNote) int {
		av, bv := -1.0, -1.0
		if a.Score != nil && a.Score.Value != nil {
			av = *a.Score.Value
		}
		if b.Score != nil && b.Score.Value != nil {
			bv = *b.Score.Value
		}
		if av == bv {
			return 0
		}
		if av > bv {
			return -1
		}
		return 1
	})
	return out
}

// ScoreProfile aplica a fórmula da matilha no perfil público. HLTV e multikills
// ficam sem dado: eles somam as partidas, e aqui só entrou o perfil.
func ScoreProfile(p *leetify.Profile, now time.Time) *Score {
	if p == nil || p.PrivacyMode != "public" {
		return nil
	}
	pl := &Player{ID: p.Steam64ID, Name: p.Name, Profile: p}
	derive(pl, now)
	return ComputeScores([]*Player{pl})[pl.ID]
}

func pct100(v *float64) *float64 {
	if !ok(v) {
		return nil
	}
	x := *v * 100
	return &x
}

func reactionMS(v *float64) *float64 {
	if !ok(v) || *v <= 0 {
		return nil
	}
	x := *v * 1000
	return &x
}

func tradePct(s leetify.MatchPlayerStats) *float64 {
	if s.TradeKillOpportunities <= 0 || math.IsNaN(s.TradeKillsSucceed) {
		return nil
	}
	x := 100 * s.TradeKillsSucceed / s.TradeKillOpportunities
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil
	}
	return &x
}

func flashFriend(s leetify.MatchPlayerStats) *float64 {
	if s.FlashbangThrown <= 0 {
		return nil
	}
	x := s.FlashbangHitFriend / s.FlashbangThrown
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil
	}
	return &x
}

func nint(v float64) int {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return int(math.Round(v))
}
