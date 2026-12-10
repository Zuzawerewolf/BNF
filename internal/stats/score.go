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
//     disso trava na ponta. A escala não depende da matilha, então a base de um não muda
//     porque outro jogou, e o último do grupo não vira 0 só por ser o último.
//  2. Base = média ponderada dos componentes que o jogador tem. Componente sem dado sai da
//     conta junto com o peso dele: não vira 0 e não pune. A exceção é o FACEIT Elo, que
//     vale NoFaceitElo para quem não tem FACEIT (Fallback).
//  3. Volume: + VolumeBonus × partidas ÷ (partidas + VolumeHalf), com o total de partidas
//     do Leetify. Cresce sempre, mas devagar: quem joga mais passa na frente sem disparar.
//  4. Melhor que a média: + BetterBonus por número marcado "melhor que a média" no perfil
//     (CompareLines contra a média da matilha). É a única parte que depende dos outros.
//  5. Sem Premier (ranks.premier vazio, o "sem Premier" do site): − NoPremierPenalty.
//  6. Trava em [MinScore, MaxScore].

type ScoreComponent struct {
	ID     string
	Label  string
	Field  string
	Weight float64
	// Lo vale 0 e Hi vale 100. Quando menor é melhor (tempo de reação, flash no time), Lo > Hi.
	Lo, Hi float64
	// Ours marca componente calculado pelo BNF; Steam, componente que vem da Steam.
	Ours  bool
	Steam bool
	Get   func(*Player) *float64
	// Fallback é o valor de quem não tem o dado, só na Nota do Grupo. Sem ele, o
	// componente sai da conta.
	Fallback *float64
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

// competitiveRankType é o rank_type do Competitivo (patente por mapa) nas partidas recentes.
// Nos dados reais do Leetify essas partidas chegam como data_source "matchmaking" (às vezes
// "matchmaking_competitive") com rank_type 12.
const competitiveRankType = 12

const (
	// GlobalElite é a patente mais alta do Competitivo; 0 é "sem patente".
	GlobalElite = 18
	// NoFaceitElo é o Elo que vale para quem não tem FACEIT, só na Nota do Grupo.
	NoFaceitElo = 700
	// MaxFaceitElo é o Elo que vale 100 na régua; acima disso trava na ponta.
	MaxFaceitElo = 2001
	// BetterBonus é o que cada número "melhor que a média" do perfil soma na nota.
	BetterBonus = 0.5
)

// RankedMaps são os mapas que entram na Patente por mapa.
var RankedMaps = []string{"de_ancient", "de_anubis", "de_cache", "de_dust2", "de_inferno", "de_mirage", "de_nuke"}

// ScoreComponents em ordem de peso. Os pesos são relativos: a conta divide pelo total
// dos componentes que o jogador tem.
var ScoreComponents = []ScoreComponent{
	{ID: "premier_peak", Label: "Premier Peak", Field: "maior entre ranks.premier e o rank das partidas Premier em recent_matches",
		Weight: 1.5, Lo: 0, Hi: 30000, Ours: true, Get: premierPeak},
	{ID: "premier", Label: "Premier (temporada atual)", Field: "ranks.premier",
		Weight: 1.4, Lo: 0, Hi: 30000, Get: prof(func(p *Player) *float64 { return p.Profile.Ranks.Premier })},
	{ID: "hltv", Label: "HLTV Rating 1.0", Field: "kills, deaths, rounds e multikills (/matches)",
		Weight: 1.35, Lo: 0.6, Hi: 1.4, Ours: true, Get: func(p *Player) *float64 { return HLTV(p.Matches) }},
	{ID: "leetify", Label: "Leetify Rating", Field: "ranks.leetify",
		Weight: 1.3, Lo: -5, Hi: 4, Get: prof(func(p *Player) *float64 { return p.Profile.Ranks.Leetify })},
	{ID: "faceit", Label: "FACEIT Elo", Field: "games.cs2.faceit_elo (FACEIT Data API) ou ranks.faceit_elo; sem FACEIT vale 700",
		Weight: 1.3, Lo: 0, Hi: MaxFaceitElo, Get: (*Player).FaceitElo, Fallback: f(NoFaceitElo)},
	{ID: "hours", Label: "Tempo de jogo no CS", Field: "horas de CS2 na Steam (playtime_forever)",
		Weight: 1.3, Lo: 0, Hi: 4000, Steam: true, Get: hours},
	{ID: "multikills", Label: "Multikills", Field: "rounds com 3+ kills a cada 100 rounds (multi3k + multi4k + multi5k, /matches)",
		Weight: 1.25, Lo: 0, Hi: 8, Ours: true, Get: func(p *Player) *float64 { return Multikills(p.Matches) }},
	{ID: "map_rank", Label: "Patente por mapa", Field: "média, nos mapas com patente, do maior rank entre ranks.competitive e as partidas do Competitivo em recent_matches",
		Weight: 1.25, Lo: 0, Hi: GlobalElite, Ours: true, Get: mapRank},
	{ID: "flash_kill", Label: "Flashbangs Leading to Kill", Field: "stats.flashbang_leading_to_kill",
		Weight: 1.2, Lo: 0, Hi: 12, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.FlashbangLeadingToKill })},
	{ID: "aim", Label: "Aim", Field: "rating.aim",
		Weight: 1.15, Lo: 0, Hi: 100, Get: prof(func(p *Player) *float64 { return p.Profile.Rating.Aim })},
	{ID: "hs", Label: "Head Accuracy", Field: "stats.accuracy_head",
		Weight: 1.15, Lo: 5, Hi: 25, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.AccuracyHead })},
	{ID: "preaim", Label: "Preaim", Field: "stats.preaim",
		Weight: 1.15, Lo: 16, Hi: 7, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.Preaim })},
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
	{ID: "reaction", Label: "Reaction Time", Field: "stats.reaction_time_ms",
		Weight: 1.05, Lo: 750, Hi: 450, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.ReactionTimeMs })},
	{ID: "spray", Label: "Spray Accuracy", Field: "stats.spray_accuracy",
		Weight: 1, Lo: 20, Hi: 45, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.SprayAccuracy })},
	{ID: "strafe", Label: "Counter-Strafing", Field: "stats.counter_strafing_good_shots_ratio",
		Weight: 1, Lo: 50, Hi: 100, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.CounterStrafingGoodShotsRatio })},
	{ID: "trades", Label: "Trade Kill Success", Field: "stats.trade_kills_success_percentage",
		Weight: 1, Lo: 20, Hi: 60, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.TradeKillsSuccessPercentage })},
	{ID: "flash_friend", Label: "Teammates Flashed per Flashbang", Field: "stats.flashbang_hit_friend_per_flashbang",
		Weight: 1, Lo: 0.95, Hi: 0, Get: prof(func(p *Player) *float64 { return p.Profile.Stats.FlashbangHitFriendPerFlashbang })},
	{ID: "winrate", Label: "Winrate", Field: "winrate",
		Weight: 1, Lo: 0.2, Hi: 0.7, Get: prof(func(p *Player) *float64 { return p.Profile.Winrate })},
}

type ComponentScore struct {
	ID           string
	Label        string
	Field        string
	Raw          *float64
	Normalized   *float64
	Weight       float64 // fração do peso total que este jogador tem (0 quando falta o dado)
	Contribution float64
	// Fallback diz que Raw é o valor de quem não tem o dado (FACEIT ausente vale 700 de Elo).
	Fallback bool
}

type Score struct {
	Value      *float64
	LowData    bool
	Base       float64 // média ponderada 0–100, antes de volume, bônus e punição
	Volume     float64 // bônus de volume
	Better     int     // números do perfil "melhor que a média" (CountBetter)
	Bonus      float64 // Better × BetterBonus
	Penalty    float64 // 0 ou NoPremierPenalty
	Components []ComponentScore
	// Ajustes da BNF 1.2 (nota12.go), por cima da nota de cima. Value já vem com eles; Pre é a
	// nota antes deles, a que as contas da própria fórmula enxergam.
	Pre      float64
	Adjusted bool
	// Rating4 é a conquista do bônus permanente (Leetify Rating ≥ Rating4Min no Partida a Partida).
	Rating4      *store.Rating4
	Rating4Bonus float64
	// Tops são os rankings em que está no TOP 5 e que dão bônus; TopBonus é a soma.
	Tops     []RankTop
	TopBonus float64
	// Punish é a punição de quem fez PunishKills kills ou menos numa partida recente.
	Punish *Punish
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

// mapRank é a média da patente de pico nos RankedMaps em que o jogador tem patente.
// Mapa sem patente sai da média; sem nenhum mapa, o componente sai da conta.
func mapRank(p *Player) *float64 {
	sum, n := 0.0, 0
	for _, m := range MapPeaks(p) {
		sum += m.Rank
		n++
	}
	if n == 0 {
		return nil
	}
	return f(sum / float64(n))
}

// MapPeak é a maior patente do Competitivo que a API mostra num mapa.
type MapPeak struct {
	Map  string
	Rank float64
}

// MapPeaks devolve o pico de patente de cada um dos RankedMaps em que o jogador tem
// patente, na ordem de RankedMaps. O pico é o maior entre ranks.competitive (a patente
// atual) e o rank das partidas do Competitivo daquele mapa em recent_matches: a API não
// manda o pico de todos os tempos, e o cache não guarda histórico.
func MapPeaks(p *Player) []MapPeak {
	if p == nil || p.Profile == nil {
		return nil
	}
	valid := func(v float64) bool {
		return !math.IsNaN(v) && v >= 1 && v <= GlobalElite
	}
	peak := map[string]*MapPeak{}
	for _, m := range RankedMaps {
		peak[m] = &MapPeak{Map: m}
	}
	for _, c := range p.Profile.Ranks.Competitive {
		if mp := peak[c.MapName]; mp != nil && valid(c.Rank) {
			mp.Rank = math.Max(mp.Rank, c.Rank)
		}
	}
	for _, m := range p.Profile.RecentMatches {
		comp := (m.DataSource == "matchmaking" && m.RankType != nil && *m.RankType == competitiveRankType) ||
			(m.DataSource == "matchmaking_competitive" && (m.RankType == nil || *m.RankType == competitiveRankType))
		if !comp || !ok(m.Rank) {
			continue
		}
		if mp := peak[m.MapName]; mp != nil && valid(*m.Rank) {
			mp.Rank = math.Max(mp.Rank, *m.Rank)
		}
	}
	var out []MapPeak
	for _, m := range RankedMaps {
		if mp := peak[m]; mp.Rank > 0 {
			out = append(out, *mp)
		}
	}
	return out
}

// FaceitElo é o Elo FACEIT de CS2. Vale primeiro o da FACEIT Data API, que é a fonte do
// número e chega com prazo de validade; sem ele, o ranks.faceit_elo do Leetify. Elo 0 ou
// negativo conta como sem FACEIT. É o mesmo número do card "FACEIT Elo" do perfil.
func (p *Player) FaceitElo() *float64 {
	if p == nil {
		return nil
	}
	if p.Faceit != nil && p.Faceit.Elo > 0 {
		return f(float64(p.Faceit.Elo))
	}
	if p.Profile != nil {
		if v := p.Profile.Ranks.FaceitElo; ok(v) && *v > 0 {
			return f(*v)
		}
	}
	return nil
}

// hours são as horas de CS2 na Steam, quando o perfil mostra.
func hours(p *Player) *float64 {
	if p == nil || p.SteamCS == nil || !p.SteamCS.HasTime || p.SteamCS.Minutes < 0 {
		return nil
	}
	return f(float64(p.SteamCS.Minutes) / 60)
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
// Profile e Matches sem as partidas com cheater, e Streak/Form/KD calculados delas.
// A lista recebida é a matilha da comparação "melhor que a média": precisa ser a mesma
// que a página do jogador usa (View.Ranked), para o bônus e o rótulo baterem.
func ComputeScores(players []*Player) map[string]*Score {
	out := make(map[string]*Score, len(players))
	pack := make([]*Player, 0, len(players))
	for _, p := range players {
		if p != nil && p.Profile != nil {
			pack = append(pack, p)
		}
	}
	avgs := PackAverages(pack)
	for _, p := range pack {
		out[p.ID] = scoreOne(p, true, CountBetter(CompareWith(p, avgs)))
	}
	return out
}

// ScoreOutside calcula a nota de quem está fora do ranking (Unranked) com a mesma fórmula da
// matilha, comparando com a média de pack (a matilha ranqueada, a mesma de ComputeScores). Quem
// entra aqui não muda a média nem o bônus dos outros. A nota serve para o perfil e para o
// sorteio do mix; o ranking, os pódios e as médias não a usam.
func ScoreOutside(players, pack []*Player) map[string]*Score {
	out := make(map[string]*Score, len(players))
	var withProfile []*Player
	for _, p := range pack {
		if p != nil && p.Profile != nil {
			withProfile = append(withProfile, p)
		}
	}
	avgs := PackAverages(withProfile)
	for _, p := range players {
		if p != nil && p.Profile != nil {
			out[p.ID] = scoreOne(p, true, CountBetter(CompareWith(p, avgs)))
		}
	}
	return out
}

// scoreOne aplica a fórmula. matilha liga o que é só da Nota do Grupo: a punição de quem
// está sem Premier e os 700 de Elo de quem não tem FACEIT. A conta de uma partida ou de um pro
// não usa, porque Premier não é número do mapa e pro sem dado não é pro sem FACEIT.
// better é quantos números do perfil estão "melhor que a média" (0 fora da matilha).
func scoreOne(p *Player, matilha bool, better int) *Score {
	s := &Score{LowData: p.Profile.TotalMatches < LowDataMatches}
	total, have := 0.0, 0
	for _, c := range ScoreComponents {
		cs := ComponentScore{ID: c.ID, Label: c.Label, Field: c.Field}
		v := c.Get(p)
		if ok(v) {
			have++
		} else if matilha && ok(c.Fallback) {
			v, cs.Fallback = c.Fallback, true
		}
		if ok(v) {
			raw, n := *v, scale(*v, c.Lo, c.Hi)
			cs.Raw, cs.Normalized = &raw, &n
			total += c.Weight
		}
		s.Components = append(s.Components, cs)
	}
	// Só o valor de quem não tem o dado não basta para ter nota.
	if total > 0 && have > 0 {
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
		if better > 0 {
			s.Better = better
			s.Bonus = BetterBonus * float64(better)
		}
		if matilha && !HasPremier(p) {
			s.Penalty = NoPremierPenalty
		}
		v := math.Max(MinScore, math.Min(MaxScore, s.Base+s.Volume+s.Bonus-s.Penalty))
		v = math.Round(v*10) / 10
		s.Value = &v
	}
	return s
}
