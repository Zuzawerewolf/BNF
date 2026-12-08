package stats

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

type Unit int

const (
	UnitPlain    Unit = iota // número como o Leetify mostra, sem símbolo
	UnitSigned               // Leetify Rating: +1.43
	UnitPercent              // valor já em 0–100
	UnitFraction             // fração 0–1 mostrada em %, como o winrate no Leetify
	UnitMs
	UnitDegrees
	UnitInt
	UnitPremier
)

type RankingDef struct {
	ID    string
	Title string
	// Ours marca métrica calculada pelo BNF; as outras vêm do Leetify sem alteração.
	Ours bool
	// Steam marca métrica que vem da Steam e vale para a matilha inteira, com ou sem Leetify.
	Steam bool
	// Faceit marca métrica que vem da FACEIT Data API.
	Faceit bool
	Field  string
	Desc   bool
	Unit   Unit
	Digits int
	// Note é uma frase nossa, mostrada embaixo do título. Nunca substitui o nome da métrica.
	Note string
	Get  func(*Player) *float64
}

type RankingEntry struct {
	ID    string
	Value float64
}

type Ranking struct {
	Def     RankingDef
	Entries []RankingEntry
}

func f(v float64) *float64 { return &v }

func prof(get func(*Player) *float64) func(*Player) *float64 {
	return func(p *Player) *float64 {
		if p.Profile == nil {
			return nil
		}
		return get(p)
	}
}

var Rankings = []RankingDef{
	{ID: "nota", Title: "Nota do Grupo", Ours: true, Field: "nota", Desc: true, Unit: UnitPlain, Digits: 1,
		Note: "A nossa nota de 10 a 100, juntando Premier, HLTV, Leetify e outros números, cada um com seu peso.", Get: func(p *Player) *float64 { return p.ScoreValue() }},
	{ID: "premier", Title: "Premier", Field: "ranks.premier", Desc: true, Unit: UnitPremier,
		Get: prof(func(p *Player) *float64 { return p.Profile.Ranks.Premier })},
	{ID: "leetify", Title: "Leetify Rating", Field: "ranks.leetify", Desc: true, Unit: UnitSigned, Digits: 2,
		Get: prof(func(p *Player) *float64 { return p.Profile.Ranks.Leetify })},
	{ID: "faceit", Title: "FACEIT Elo", Field: "ranks.faceit_elo", Desc: true, Unit: UnitInt,
		Get: prof(func(p *Player) *float64 { return p.Profile.Ranks.FaceitElo })},
	{ID: "aim", Title: "Aim", Field: "rating.aim", Desc: true, Unit: UnitInt,
		Get: prof(func(p *Player) *float64 { return p.Profile.Rating.Aim })},
	{ID: "positioning", Title: "Positioning", Field: "rating.positioning", Desc: true, Unit: UnitInt,
		Get: prof(func(p *Player) *float64 { return p.Profile.Rating.Positioning })},
	{ID: "utility", Title: "Utility", Field: "rating.utility", Desc: true, Unit: UnitInt,
		Get: prof(func(p *Player) *float64 { return p.Profile.Rating.Utility })},
	{ID: "hs", Title: "Head Accuracy", Field: "stats.accuracy_head", Desc: true, Unit: UnitPercent, Digits: 1,
		Get: prof(func(p *Player) *float64 { return p.Profile.Stats.AccuracyHead })},
	{ID: "reaction", Title: "Reaction Time", Field: "stats.reaction_time_ms", Desc: false, Unit: UnitMs,
		Get: prof(func(p *Player) *float64 { return p.Profile.Stats.ReactionTimeMs })},
	{ID: "preaim", Title: "Preaim", Field: "stats.preaim", Desc: false, Unit: UnitDegrees, Digits: 1,
		Get: prof(func(p *Player) *float64 { return p.Profile.Stats.Preaim })},
	{ID: "spray", Title: "Spray Accuracy", Field: "stats.spray_accuracy", Desc: true, Unit: UnitPercent, Digits: 1,
		Get: prof(func(p *Player) *float64 { return p.Profile.Stats.SprayAccuracy })},
	{ID: "winrate", Title: "Winrate", Field: "winrate", Desc: true, Unit: UnitFraction, Digits: 1,
		Get: prof(func(p *Player) *float64 { return p.Profile.Winrate })},
	{ID: "kd", Title: "K/D", Ours: true, Field: "Σ kills ÷ Σ deaths (/matches)", Desc: true, Unit: UnitPlain, Digits: 2,
		Note: "Somado das partidas recentes que o Leetify devolve.", Get: func(p *Player) *float64 { return p.KD }},
	{ID: "flash_thrown", Title: "Flashbangs Thrown", Field: "stats.flashbang_thrown", Desc: true, Unit: UnitPlain, Digits: 2,
		Get: prof(func(p *Player) *float64 { return p.Profile.Stats.FlashbangThrown })},
	{ID: "flash_foe", Title: "Enemies Flashed per Flashbang", Field: "stats.flashbang_hit_foe_per_flashbang", Desc: true, Unit: UnitPlain, Digits: 2,
		Get: prof(func(p *Player) *float64 { return p.Profile.Stats.FlashbangHitFoePerFlashbang })},
	{ID: "flash_kill", Title: "Flashbangs Leading to Kill", Field: "stats.flashbang_leading_to_kill", Desc: true, Unit: UnitPlain, Digits: 2,
		Get: prof(func(p *Player) *float64 { return p.Profile.Stats.FlashbangLeadingToKill })},
	{ID: "flash_friend", Title: "Teammates Flashed per Flashbang", Field: "stats.flashbang_hit_friend_per_flashbang", Desc: true, Unit: UnitPlain, Digits: 2,
		Note: "Aqui o primeiro lugar não é motivo de orgulho. Óculos escuros pro time.",
		Get:  prof(func(p *Player) *float64 { return p.Profile.Stats.FlashbangHitFriendPerFlashbang })},
	{ID: "trades", Title: "Trade Kill Success", Field: "stats.trade_kills_success_percentage", Desc: true, Unit: UnitPercent, Digits: 1,
		Get: prof(func(p *Player) *float64 { return p.Profile.Stats.TradeKillsSuccessPercentage })},
	{ID: "hltv1", Title: "HLTV Rating 1.0", Ours: true, Field: "fórmula pública do HLTV 1.0 (/matches)", Desc: true, Unit: UnitPlain, Digits: 2,
		Note: "Conta do BNF com a fórmula aberta do HLTV 1.0 nas partidas recentes. O 2.0 tem fórmula fechada.",
		Get:  func(p *Player) *float64 { return p.HLTV1 }},
	{ID: "adr", Title: "ADR", Ours: true, Field: "Σ dano ÷ Σ rounds (/matches)", Desc: true, Unit: UnitPlain, Digits: 1,
		Note: "Dano médio por round nas partidas recentes.",
		Get:  func(p *Player) *float64 { return p.ADR }},
	{ID: "aces", Title: "Aces", Ours: true, Field: "Σ multi5k (/matches)", Desc: true, Unit: UnitInt,
		Note: "Contados nas partidas recentes que o Leetify devolve.", Get: func(p *Player) *float64 {
			if p.Profile == nil || len(p.Matches) == 0 {
				return nil
			}
			return f(float64(p.Aces))
		}},
	{ID: "week", Title: "Partidas na semana", Ours: true, Field: "partidas nos últimos 7 dias (/matches)", Desc: true, Unit: UnitInt,
		Get: func(p *Player) *float64 {
			if p.Profile == nil {
				return nil
			}
			return f(float64(p.Week))
		}},
}

// SteamRankings vêm da Steam e entram com todo mundo da lista, inclusive quem não tem Leetify.
var SteamRankings = []RankingDef{
	{ID: "horas2w", Title: "Horas nas últimas 2 semanas", Steam: true, Field: "playtime_2weeks (Steam)", Desc: true, Unit: UnitPlain, Digits: 1,
		Note: "Quem mais abriu o CS2 nos últimos 14 dias.",
		Get: func(p *Player) *float64 {
			if p.SteamCS == nil || !p.SteamCS.HasTime {
				return nil
			}
			return f(p.SteamCS.Hours2W())
		}},
	{ID: "kd_steam", Title: "K/D de carreira", Steam: true, Field: "total_kills ÷ total_deaths (Steam)", Desc: true, Unit: UnitPlain, Digits: 2,
		Note: "Desde o CS:GO, somando tudo que a Steam guarda.",
		Get: func(p *Player) *float64 {
			if !p.SteamHas() || p.SteamCS.Deaths == 0 {
				return nil
			}
			return f(p.SteamCS.KD())
		}},
	{ID: "inv_valor", Title: "Inventário mais valioso", Steam: true, Field: "inventário público × menor preço na Skinport, em reais", Desc: true, Unit: UnitInt,
		Note: "Valor de mercado das skins em reais, pelo menor preço à venda na Skinport.",
		Get: func(p *Player) *float64 {
			if p.Wealth == nil {
				return nil
			}
			return f(p.Wealth.BRL)
		}},
	{ID: "skins", Title: "Mais skins", Steam: true, Field: "itens vendáveis do inventário público", Desc: true, Unit: UnitInt,
		Get: func(p *Player) *float64 {
			if p.Wealth == nil {
				return nil
			}
			return f(float64(p.Wealth.Skins))
		}},
	{ID: "anos", Title: "Anos de Steam", Steam: true, Field: "timecreated (Steam)", Desc: true, Unit: UnitPlain, Digits: 1,
		Note: "Idade da conta da Steam.",
		Get: func(p *Player) *float64 {
			if p.Since.IsZero() {
				return nil
			}
			return f(time.Since(p.Since).Hours() / 24 / 365.25)
		}},
	{ID: "hs_steam", Title: "HS% de carreira", Steam: true, Field: "total_kills_headshot ÷ total_kills (Steam)", Desc: true, Unit: UnitPercent, Digits: 1,
		Get: func(p *Player) *float64 {
			if !p.SteamHas() || p.SteamCS.Kills == 0 {
				return nil
			}
			return f(p.SteamCS.HS())
		}},
}

func RankingByID(id string) *RankingDef {
	for i := range Rankings {
		if Rankings[i].ID == id {
			return &Rankings[i]
		}
	}
	for i := range SteamRankings {
		if SteamRankings[i].ID == id {
			return &SteamRankings[i]
		}
	}
	return nil
}

// tieBreak: Leetify Rating maior primeiro (nulos no fim), depois nome.
func tieBreak(a, b *Player) int {
	if a.Profile == nil || b.Profile == nil {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	}
	la, lb := a.Profile.Ranks.Leetify, b.Profile.Ranks.Leetify
	switch {
	case ok(la) && ok(lb) && *la != *lb:
		return cmp.Compare(*lb, *la)
	case ok(la) && !ok(lb):
		return -1
	case !ok(la) && ok(lb):
		return 1
	}
	return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
}

// BuildRankings ordena do melhor ao pior; quem não tem o valor fica de fora.
func BuildRankings(players []*Player) []Ranking { return build(Rankings, players) }

// BuildSteamRankings monta os ranks da Steam com a lista toda, sem os convidados.
func BuildSteamRankings(players []*Player) []Ranking {
	var members []*Player
	for _, p := range players {
		if !p.Guest {
			members = append(members, p)
		}
	}
	return build(SteamRankings, members)
}

func build(defs []RankingDef, players []*Player) []Ranking {
	out := make([]Ranking, 0, len(defs))
	for _, def := range defs {
		type row struct {
			p *Player
			v float64
		}
		rows := []row{}
		for _, p := range players {
			if v := def.Get(p); ok(v) {
				rows = append(rows, row{p, *v})
			}
		}
		slices.SortStableFunc(rows, func(a, b row) int {
			if a.v != b.v {
				if def.Desc {
					return cmp.Compare(b.v, a.v)
				}
				return cmp.Compare(a.v, b.v)
			}
			return tieBreak(a.p, b.p)
		})
		r := Ranking{Def: def}
		for _, x := range rows {
			r.Entries = append(r.Entries, RankingEntry{ID: x.p.ID, Value: x.v})
		}
		out = append(out, r)
	}
	return out
}

// FaceitRanking é o Elo da FACEIT lido direto da FACEIT Data API, com a matilha toda.
var FaceitRanking = RankingDef{ID: "faceit", Title: "FACEIT Elo", Faceit: true, Field: "games.cs2.faceit_elo (FACEIT Data API)", Desc: true, Unit: UnitInt,
	Get: func(p *Player) *float64 {
		if p.Faceit == nil {
			return nil
		}
		return f(float64(p.Faceit.Elo))
	}}

// useFaceitAPI troca o FACEIT Elo que vem do Leetify pelo da própria FACEIT quando
// há dado dela, porque assim entra quem não tem Leetify.
func useFaceitAPI(v *View) {
	has := false
	for _, p := range v.Players {
		if p.Faceit != nil {
			has = true
			break
		}
	}
	if !has {
		return
	}
	for i := range v.Rankings {
		if v.Rankings[i].Def.ID == "faceit" {
			var members []*Player
			for _, p := range v.Players {
				if !p.Guest {
					members = append(members, p)
				}
			}
			v.Rankings[i] = build([]RankingDef{FaceitRanking}, members)[0]
		}
	}
}
