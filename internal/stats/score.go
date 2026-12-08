package stats

import (
	"math"

	"github.com/Zuzawerewolf/BNF/internal/store"
)

// Nota do Grupo: métrica do BNF, não do Leetify.
//
// Entrada: os jogadores da matilha (convidados ficam de fora). Tudo que sai de partida
// (HLTV, multikills, sequência, Premier das partidas) usa só p.Matches e p.Profile.RecentMatches do
// próprio Player, que a montagem da view já entrega sem as partidas marcadas como
// "tinha cheater". Nada aqui relê o store.
//
// A conta, em ordem:
//  1. Cada componente vira 0–100 numa escala fixa: Lo vale 0, Hi vale 100, e o que passa
//     disso trava na ponta. A escala não depende da matilha, então a nota de um não muda
//     porque outro jogou, e o último do grupo não vira 0 só por ser o último.
//  2. Base = média ponderada dos componentes que o jogador tem. Componente sem dado sai da
//     conta junto com o peso dele: não vira 0 e não pune.
//  3. Volume: + VolumeBonus × partidas ÷ (partidas + VolumeHalf), com o total de partidas
//     do Leetify. Cresce sempre, mas devagar: quem joga mais passa na frente sem disparar.
//  4. Sem Premier (ranks.premier vazio, o "sem Premier" do site): − NoPremierPenalty.
//  5. Trava em [MinScore, MaxScore].

type ScoreComponent struct {
	ID     string
	Label  string
	Field  string
	Weight float64
	// Lo vale 0 e Hi vale 100. Quando menor é melhor (tempo de reação, flash no time), Lo > Hi.
	Lo, Hi float64
	// Ours marca componente calculado pelo BNF a partir das partidas.
	Ours bool
	Get  func(*Player) *float64
}

const (
	LowDataMatches   = 10
	MinScore         = 10.0
	MaxScore         = 100.0
	NoPremierPenalty = 30.0
	VolumeBonus      = 6.0
	VolumeHalf       = 250.0 // com 250 partidas o bônus de volume chega na metade
)

// premierRankType é o rank_type do Premier nas partidas recentes do Leetify.
const premierRankType = 11

// ScoreComponents em ordem de peso. Os pesos são relativos: a conta divide pelo total
// dos componentes que o jogador tem.
var ScoreComponents = []ScoreComponent{
	{ID: "premier_peak", Label: "Premier Peak", Field: "maior entre ranks.premier e o rank das partidas Premier em recent_matches",
		Weight: 1.5, Lo: 0, Hi: 30000, Ours: true, Get: premierPeak},
	{ID: "premier", Label: "Premier (temporada atual)", Field: "ranks.premier",
		Weight: 1.4, Lo: 0, Hi: 30000, Get: prof(func(p *Player) *float64 { return p.Profile.Ranks.Premier })},
	{ID: "hltv", Label: "HLTV Rating 1.0", Field: "kills, deaths, rounds e multikills (/matches)",
		Weight: 1.35, Lo: 0.5, Hi: 1.5, Ours: true, Get: func(p *Player) *float64 { return HLTV(p.Matches) }},
	{ID: "leetify", Label: "Leetify Rating", Field: "ranks.leetify",
		Weight: 1.3, Lo: -5, Hi: 5, Get: prof(func(p *Player) *float64 { return p.Profile.Ranks.Leetify })},
	{ID: "multikills", Label: "Multikills", Field: "rounds com 3+ kills a cada 100 rounds (multi3k + multi4k + multi5k, /matches)",
		Weight: 1.25, Lo: 0, Hi: 8, Ours: true, Get: func(p *Player) *float64 { return Multikills(p.Matches) }},
	{ID: "flash_kill", Label: "Flashbangs Leading to Kill", Field: "stats.flashbang_leading_to_kill",
		Weight: 1.2, Lo: 0, Hi: 12, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.FlashbangLeadingToKill })},
	{ID: "aim", Label: "Aim", Field: "rating.aim",
		Weight: 1.15, Lo: 0, Hi: 100, Get: prof(func(p *Player) *float64 { return p.Profile.Rating.Aim })},
	{ID: "utility", Label: "Utility", Field: "rating.utility",
		Weight: 1.1, Lo: 0, Hi: 100, Get: prof(func(p *Player) *float64 { return p.Profile.Rating.Utility })},
	{ID: "positioning", Label: "Positioning", Field: "rating.positioning",
		Weight: 1.1, Lo: 0, Hi: 100, Get: prof(func(p *Player) *float64 { return p.Profile.Rating.Positioning })},
	{ID: "streak", Label: "Win Streak", Field: "sequência atual nas partidas recentes (derrotas contam negativo)",
		Weight: 1.05, Lo: -5, Hi: 5, Ours: true, Get: func(p *Player) *float64 {
			if len(p.Form) == 0 {
				return nil
			}
			return f(float64(p.Streak))
		}},
	{ID: "hs", Label: "Head Accuracy", Field: "stats.accuracy_head",
		Weight: 1, Lo: 5, Hi: 30, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.AccuracyHead })},
	{ID: "reaction", Label: "Reaction Time", Field: "stats.reaction_time_ms",
		Weight: 1, Lo: 750, Hi: 450, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.ReactionTimeMs })},
	{ID: "preaim", Label: "Preaim", Field: "stats.preaim",
		Weight: 1, Lo: 16, Hi: 6, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.Preaim })},
	{ID: "spray", Label: "Spray Accuracy", Field: "stats.spray_accuracy",
		Weight: 1, Lo: 20, Hi: 55, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.SprayAccuracy })},
	{ID: "strafe", Label: "Counter-Strafing", Field: "stats.counter_strafing_good_shots_ratio",
		Weight: 1, Lo: 50, Hi: 100, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.CounterStrafingGoodShotsRatio })},
	{ID: "trades", Label: "Trade Kill Success", Field: "stats.trade_kills_success_percentage",
		Weight: 1, Lo: 20, Hi: 70, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.TradeKillsSuccessPercentage })},
	{ID: "flash_friend", Label: "Teammates Flashed per Flashbang", Field: "stats.flashbang_hit_friend_per_flashbang",
		Weight: 1, Lo: 0.8, Hi: 0, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.FlashbangHitFriendPerFlashbang })},
	{ID: "winrate", Label: "Winrate", Field: "winrate",
		Weight: 1, Lo: 0.3, Hi: 0.7, Get: prof(func(p *Player) *float64 { return p.Profile.Winrate })},
}

type ComponentScore struct {
	ID           string
	Label        string
	Field        string
	Raw          *float64
	Normalized   *float64
	Weight       float64 // fração do peso total que este jogador tem (0 quando falta o dado)
	Contribution float64
}

type Score struct {
	Value      *float64
	LowData    bool
	Base       float64 // média ponderada 0–100, antes de volume e punição
	Volume     float64 // bônus de volume
	Penalty    float64 // 0 ou NoPremierPenalty
	Components []ComponentScore
}

func ok(v *float64) bool { return v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) }

// premierPeak é o maior Premier que a API mostra: o atual e o de cada partida Premier
// das recentes. O pico de todos os tempos não vem da API, e o cache não guarda histórico.
func premierPeak(p *Player) *float64 {
	if p.Profile == nil {
		return nil
	}
	var best *float64
	take := func(v *float64) {
		if ok(v) && *v > 0 && (best == nil || *v > *best) {
			best = f(*v)
		}
	}
	take(p.Profile.Ranks.Premier)
	for _, m := range p.Profile.RecentMatches {
		if m.DataSource == "matchmaking" && (m.RankType == nil || *m.RankType == premierRankType) {
			take(m.Rank)
		}
	}
	return best
}

// HLTV é o HLTV Rating 1.0 (fórmula pública) somado nas partidas recebidas:
// (kills/round ÷ 0,679 + 0,7 × sobrevivência/round ÷ 0,317 + multikills/round ÷ 1,277) ÷ 2,7,
// com multikills = 1K + 4×2K + 9×3K + 16×4K + 25×5K.
func HLTV(ms []store.PlayerMatch) *float64 {
	var rounds, kills, deaths, multi float64
	for _, m := range ms {
		if m.Rounds <= 0 {
			continue
		}
		rounds += float64(m.Rounds)
		kills += float64(m.Kills)
		deaths += float64(m.Deaths)
		multi += float64(m.Multi1k + 4*m.Multi2k + 9*m.Multi3k + 16*m.Multi4k + 25*m.Multi5k)
	}
	if rounds <= 0 {
		return nil
	}
	survived := math.Max(0, rounds-deaths)
	r := (kills/rounds/0.679 + 0.7*survived/rounds/0.317 + multi/rounds/1.277) / 2.7
	if math.IsNaN(r) || math.IsInf(r, 0) {
		return nil
	}
	return &r
}

// Multikills é quantos rounds com 3 kills ou mais o jogador teve a cada 100 rounds, nas partidas recebidas.
func Multikills(ms []store.PlayerMatch) *float64 {
	rounds, multi := 0, 0
	for _, m := range ms {
		if m.Rounds <= 0 {
			continue
		}
		rounds += m.Rounds
		multi += m.Multi3k + m.Multi4k + m.Multi5k
	}
	if rounds <= 0 {
		return nil
	}
	return f(100 * float64(multi) / float64(rounds))
}

func scale(v, lo, hi float64) float64 {
	if hi == lo {
		return 50
	}
	return math.Max(0, math.Min(100, (v-lo)/(hi-lo)*100))
}

// HasPremier diz se o jogador tem Premier na temporada (sem ele o site mostra "sem Premier").
func HasPremier(p *Player) bool {
	return p.Profile != nil && ok(p.Profile.Ranks.Premier) && *p.Profile.Ranks.Premier > 0
}

// ComputeScores calcula a nota de cada jogador com perfil. Recebe os Players já montados:
// Profile e Matches sem as partidas com cheater, e Streak/Form calculados delas.
func ComputeScores(players []*Player) map[string]*Score {
	out := make(map[string]*Score, len(players))
	for _, p := range players {
		if p == nil || p.Profile == nil {
			continue
		}
		out[p.ID] = scoreOne(p, true)
	}
	return out
}

// scoreOne aplica a fórmula. premierPenalty liga a punição de quem está sem Premier:
// a Nota do Grupo usa; a conta de uma partida de pro não, porque Premier não é número do mapa.
func scoreOne(p *Player, premierPenalty bool) *Score {
	s := &Score{LowData: p.Profile.TotalMatches < LowDataMatches}
	total := 0.0
	for _, c := range ScoreComponents {
		cs := ComponentScore{ID: c.ID, Label: c.Label, Field: c.Field}
		if v := c.Get(p); ok(v) {
			raw, n := *v, scale(*v, c.Lo, c.Hi)
			cs.Raw, cs.Normalized = &raw, &n
			total += c.Weight
		}
		s.Components = append(s.Components, cs)
	}
	if total > 0 {
		for i := range s.Components {
			cs := &s.Components[i]
			if cs.Normalized != nil {
				cs.Weight = ScoreComponents[i].Weight / total
				cs.Contribution = *cs.Normalized * cs.Weight
				s.Base += cs.Contribution
			}
		}
		if n := p.Profile.TotalMatches; n > 0 && !math.IsInf(n, 0) {
			s.Volume = VolumeBonus * n / (n + VolumeHalf)
		}
		if premierPenalty && !HasPremier(p) {
			s.Penalty = NoPremierPenalty
		}
		v := math.Max(MinScore, math.Min(MaxScore, s.Base+s.Volume-s.Penalty))
		v = math.Round(v*10) / 10
		s.Value = &v
	}
	return s
}
