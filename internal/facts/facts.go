// Package facts monta os fun facts da matilha a partir dos dados do Leetify e da Steam.
// Cada fato só entra quando o número existe; nada é inventado.
package facts

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// Part é um pedaço do texto. Com ID, é o nome de alguém da matilha.
type Part struct {
	Text string
	ID   string
}

// Fact é um fun fact pronto, em pedaços para a bot pôr negrito e o site pôr link.
type Fact struct {
	Key   string
	Parts []Part
}

// Plain é o texto corrido, sem marcação.
func (f Fact) Plain() string {
	var sb strings.Builder
	for _, p := range f.Parts {
		sb.WriteString(p.Text)
	}
	return sb.String()
}

type builder struct {
	v     *stats.View
	parts []Part
}

func (b *builder) t(s string, a ...any) *builder {
	b.parts = append(b.parts, Part{Text: fmt.Sprintf(s, a...)})
	return b
}

func (b *builder) p(id string) *builder {
	if p := b.v.ByID[id]; p != nil {
		b.parts = append(b.parts, Part{Text: p.Name, ID: id})
	}
	return b
}

// num escreve número no jeito brasileiro: 1.234 e 75,6.
func num(v float64, digits int) string {
	s := strconv.FormatFloat(v, 'f', digits, 64)
	whole, frac, _ := strings.Cut(s, ".")
	neg := strings.HasPrefix(whole, "-")
	whole = strings.TrimPrefix(whole, "-")
	var sb strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			sb.WriteByte('.')
		}
		sb.WriteRune(r)
	}
	out := sb.String()
	if neg {
		out = "-" + out
	}
	if frac != "" {
		out += "," + frac
	}
	return out
}

func members(v *stats.View) []*stats.Player {
	var out []*stats.Player
	for _, p := range v.Players {
		if !p.Guest && !p.Unranked {
			out = append(out, p)
		}
	}
	return out
}

func names(v *stats.View, ids []string) []Part {
	var out []Part
	for i, id := range ids {
		if i > 0 {
			sep := ", "
			if i == len(ids)-1 {
				sep = " e "
			}
			out = append(out, Part{Text: sep})
		}
		out = append(out, Part{Text: v.ByID[id].Name, ID: id})
	}
	return out
}

// All lista todos os fatos que os dados de agora sustentam.
func All(v *stats.View, now time.Time, mapName func(string) string) []Fact {
	if v == nil {
		return nil
	}
	var out []Fact
	add := func(key string, b *builder) {
		if len(b.parts) > 0 {
			out = append(out, Fact{Key: key, Parts: b.parts})
		}
	}
	nb := func() *builder { return &builder{v: v} }
	ms := members(v)

	// Horas de CS2.
	if r := v.Ranking("horas2w"); r != nil && len(r.Entries) > 1 {
		top := r.Entries[0]
		if top.Value >= 5 {
			add("horas2w", nb().p(top.ID).t(" jogou %s h de CS2 nas últimas duas semanas, mais que qualquer um da matilha.", num(top.Value, 0)))
		}
	}
	var best7 *stats.Player
	for _, p := range ms {
		if p.Hours7 != nil && (best7 == nil || *p.Hours7 > *best7.Hours7) {
			best7 = p
		}
	}
	if best7 != nil && *best7.Hours7 >= 5 {
		add("horas7", nb().p(best7.ID).t(" passou %s h no CS2 nos últimos 7 dias.", num(*best7.Hours7, 0)))
	}

	// Outros jogos.
	type gameSum struct {
		name    string
		minutes int
		people  int
	}
	sums := map[int]*gameSum{}
	for _, p := range ms {
		cs := 0
		var other *struct {
			name string
			min  int
		}
		for _, g := range p.Games {
			if g.AppID == 730 {
				cs = g.Minutes2W
				continue
			}
			gs := sums[g.AppID]
			if gs == nil {
				gs = &gameSum{name: g.Name}
				sums[g.AppID] = gs
			}
			gs.minutes += g.Minutes2W
			gs.people++
			if other == nil || g.Minutes2W > other.min {
				other = &struct {
					name string
					min  int
				}{g.Name, g.Minutes2W}
			}
		}
		if other != nil && other.min >= 10*60 && other.min > 2*cs && strings.Contains(strings.ToLower(other.name), "vrchat") {
			add("vrchat:"+p.ID, nb().p(p.ID).t(" passou %s h no VRChat nas últimas duas semanas e %s h no CS2. Tá goonando demais.", num(float64(other.min)/60, 0), num(float64(cs)/60, 0)))
		} else if other != nil && other.min >= 5*60 && other.min > 2*cs {
			add("outro:"+p.ID, nb().p(p.ID).t(" jogou %s h de %s e %s h de CS2 nas últimas duas semanas.", num(float64(other.min)/60, 0), other.name, num(float64(cs)/60, 0)))
		}
	}
	// Leetify.
	for _, p := range v.Ranked() {
		if p.Streak >= 4 {
			add("seq:"+p.ID, nb().p(p.ID).t(" está com %d vitórias seguidas.", p.Streak))
		}
		if p.Streak <= -4 {
			add("seql:"+p.ID, nb().p(p.ID).t(" vem de %d derrotas seguidas.", -p.Streak))
		}
	}
	if r := v.Ranking("aces"); r != nil && len(r.Entries) > 1 && r.Entries[0].Value >= 2 && r.Entries[0].Value > r.Entries[1].Value {
		add("aces", nb().p(r.Entries[0].ID).t(" fez %s aces nas partidas recentes, mais que todo mundo.", num(r.Entries[0].Value, 0)))
	}
	if r := v.Ranking("flash_friend"); r != nil && len(r.Entries) > 1 {
		add("flash", nb().p(r.Entries[0].ID).t(" é quem mais cega o próprio time, com %s aliados por flash (Teammates Flashed per Flashbang).", num(r.Entries[0].Value, 2)))
	}
	if d := v.BestDuo(5); d != nil {
		add("dupla", nb().p(d.A).t(" e ").p(d.B).t(" ganharam %d das %d partidas que jogaram juntos.", d.Wins, d.Matches))
	}
	// Carreira na Steam: o que a Steam guarda desde o CS:GO de quem deixa aberto.
	steamFacts(v, ms, add, nb)

	// Mira e reflexo, pelos ranks do Leetify.
	if r := v.Ranking("hs"); r != nil && len(r.Entries) > 2 {
		top, last := r.Entries[0], r.Entries[len(r.Entries)-1]
		add("mira", nb().p(top.ID).t(" acerta a cabeça em %s%% dos tiros que acertam, a melhor Head Accuracy da matilha.", num(top.Value, 1)))
		add("peito", nb().p(last.ID).t(" tem a menor Head Accuracy da matilha, %s%%.", num(last.Value, 1)))
	}
	if r := v.Ranking("reaction"); r != nil && len(r.Entries) > 2 {
		add("reflexo", nb().p(r.Entries[0].ID).t(" tem o reflexo mais rápido da matilha, com %s ms de Reaction Time.", num(r.Entries[0].Value, 0)))
	}
	if r := v.Ranking("preaim"); r != nil && len(r.Entries) > 2 {
		add("preaim", nb().p(r.Entries[0].ID).t(" tem o menor Preaim da matilha, %s°.", num(r.Entries[0].Value, 1)))
	}
	if r := v.Ranking("clutch"); r != nil && len(r.Entries) > 2 {
		add("clutch", nb().p(r.Entries[0].ID).t(" tem o maior Clutch da matilha, o número do Leetify para round ganho sozinho."))
	}
	if r := v.Ranking("week"); r != nil && len(r.Entries) > 1 && r.Entries[0].Value >= 10 {
		add("semana", nb().p(r.Entries[0].ID).t(" jogou %s partidas nos últimos 7 dias, mais que todo mundo.", num(r.Entries[0].Value, 0)))
	}

	// Partidas e mapas de cada um.
	var bestGame *stats.Player
	for _, p := range v.Ranked() {
		if p.BestMatch != nil && p.BestMatch.Kills >= 25 && (bestGame == nil || p.BestMatch.Kills > bestGame.BestMatch.Kills) {
			bestGame = p
		}
	}
	if bestGame != nil {
		m := bestGame.BestMatch
		add("jogo", nb().p(bestGame.ID).t(" fez %d kills e morreu %d vezes numa partida na %s, a melhor dele nas recentes.", m.Kills, m.Deaths, mapName(m.Map)))
	}
	for _, p := range v.Ranked() {
		for _, pm := range p.Maps {
			if pm.Matches >= 6 && pm.Wins*100 >= pm.Matches*75 {
				add("mapa:"+p.ID, nb().p(p.ID).t(" ganhou %d das %d partidas na %s.", pm.Wins, pm.Matches, mapName(pm.Map)))
			}
			if pm.Matches >= 6 && pm.Wins*100 <= pm.Matches*25 {
				add("mapa_ruim:"+p.ID, nb().p(p.ID).t(" ganhou só %d das %d partidas na %s.", pm.Wins, pm.Matches, mapName(pm.Map)))
			}
		}
		late, total := 0, 0
		for _, m := range p.Matches {
			h := m.FinishedAt.In(brt).Hour()
			total++
			if h < 5 {
				late++
			}
		}
		if total >= 15 && late*100 >= total*35 {
			add("coruja:"+p.ID, nb().p(p.ID).t(" joga de madrugada: %d de %d partidas terminaram depois da meia-noite.", late, total))
		}
	}

	// Ban de adversário.
	if len(v.Banned) > 0 {
		b := v.Banned[0]
		kind := "VAC"
		if b.VAC == 0 {
			kind = "ban de jogo"
		}
		days := int(b.BannedAt.Sub(b.Match.FinishedAt).Hours() / 24)
		when := "depois"
		if days >= 1 {
			when = fmt.Sprintf("%d dias depois", days)
		}
		fb := nb().t("%s jogou contra ", b.Name)
		var ids []string
		for _, n := range b.With {
			if p := v.FindPlayer(n); p != nil {
				ids = append(ids, p.ID)
			}
		}
		if len(ids) > 0 {
			fb.parts = append(fb.parts, names(v, ids)...)
		} else {
			fb.t("a matilha")
		}
		add("ban", fb.t(" na %s em %s e levou %s %s.", mapName(b.Match.Map), b.Match.FinishedAt.In(brt).Format("02/01"), kind, when))
	}

	slices.SortStableFunc(out, func(a, b Fact) int { return cmp.Compare(a.Key, b.Key) })
	return out
}

var brt = time.FixedZone("BRT", -3*60*60)

// Pick escolhe um fato ao acaso, sem repetir o anterior quando dá.
func Pick(list []Fact, r func(int) int, avoid string) (Fact, bool) {
	if len(list) == 0 {
		return Fact{}, false
	}
	for range 4 {
		f := list[r(len(list))]
		if f.Key != avoid || len(list) == 1 {
			return f, true
		}
	}
	return list[0], true
}

// Daily são os fatos do dia: até n, os mesmos para todo mundo até a meia-noite.
func Daily(list []Fact, now time.Time, n int) []Fact {
	if len(list) == 0 {
		return nil
	}
	day := now.In(brt).Format("2006-01-02")
	ranked := slices.Clone(list)
	key := func(f Fact) uint32 {
		h := fnv.New32a()
		h.Write([]byte(day + "|" + f.Key))
		return h.Sum32()
	}
	slices.SortStableFunc(ranked, func(a, b Fact) int { return cmp.Compare(key(a), key(b)) })
	// Um fato de cada tipo primeiro ("outro:fulano" e "outro:ciclano" são o mesmo tipo),
	// para os três do dia não saírem com a mesma frase.
	kind := func(f Fact) string { k, _, _ := strings.Cut(f.Key, ":"); return k }
	var out, rest []Fact
	seen := map[string]bool{}
	for _, f := range ranked {
		if !seen[kind(f)] {
			seen[kind(f)] = true
			out = append(out, f)
		} else {
			rest = append(rest, f)
		}
	}
	out = append(out, rest...)
	return out[:min(n, len(out))]
}

// weaponNames são os nomes das armas como o jogo mostra.
var weaponNames = map[string]string{
	"ak47": "AK-47", "aug": "AUG", "awp": "AWP", "bizon": "PP-Bizon", "deagle": "Desert Eagle", "elite": "Dual Berettas",
	"famas": "FAMAS", "fiveseven": "Five-SeveN", "g3sg1": "G3SG1", "galilar": "Galil AR", "glock": "Glock-18",
	"hkp2000": "P2000/USP-S", "m249": "M249", "m4a1": "M4A4/M4A1-S", "mac10": "MAC-10", "mag7": "MAG-7", "mp7": "MP7",
	"mp9": "MP9", "negev": "Negev", "nova": "Nova", "p250": "P250", "p90": "P90", "sawedoff": "Sawed-Off",
	"scar20": "SCAR-20", "sg556": "SG 553", "ssg08": "SSG 08", "tec9": "Tec-9", "ump45": "UMP-45", "xm1014": "XM1014",
}

// steamFacts tira fatos dos números de carreira da Steam: quem mais fez cada coisa.
func steamFacts(v *stats.View, ms []*stats.Player, add func(string, *builder), nb func() *builder) {
	top := func(key string) (*stats.Player, int) {
		var best *stats.Player
		n := 0
		for _, p := range ms {
			if p.SteamCS == nil || p.SteamCS.Fun == nil {
				continue
			}
			if x := p.SteamCS.Fun[key]; x > n {
				best, n = p, x
			}
		}
		return best, n
	}
	one := func(fact, key string, min int, tpl string) {
		if p, n := top(key); p != nil && n >= min {
			add(fact, nb().p(p.ID).t(tpl, num(float64(n), 0)))
		}
	}
	one("faca", "total_kills_knife", 50, " matou %s na faca, mais que qualquer um da matilha.")
	one("faca_duelo", "total_kills_knife_fight", 10, " ganhou %s duelos de faca contra faca.")
	one("zeus", "total_kills_taser", 10, " matou %s com o Zeus.")
	one("he", "total_kills_hegrenade", 100, " matou %s com HE.")
	one("molotov", "total_kills_molotov", 100, " matou %s com molotov e incendiária.")
	one("cego", "total_kills_enemy_blinded", 500, " matou %s inimigos que estavam cegos de flash.")
	one("anti_awp", "total_kills_against_zoomed_sniper", 300, " matou %s inimigos que estavam de scope aberto.")
	one("arma_inimigo", "total_kills_enemy_weapon", 500, " matou %s com arma pega do inimigo.")
	one("bomba", "total_planted_bombs", 500, " plantou %s bombas.")
	one("defuse", "total_defused_bombs", 200, " desarmou %s bombas.")
	one("janela", "total_broken_windows", 100, " quebrou %s janelas jogando CS.")
	one("doador", "total_weapons_donated", 300, " deu %s armas pros amigos.")
	one("pistol", "total_wins_pistolround", 300, " ganhou %s rounds de pistol.")
	if p, n := top("total_dominations"); p != nil && n >= 100 {
		add("dominacao", nb().p(p.ID).t(" dominou alguém %s vezes e se vingou de quem dominava ele %s vezes.", num(float64(n), 0), num(float64(p.SteamCS.Fun["total_revenges"]), 0)))
	}
	if p, n := top("total_money_earned"); p != nil && n >= 1000000 {
		add("dinheiro", nb().p(p.ID).t(" já ganhou $%s de dinheiro de jogo, o maior saldo da matilha.", num(float64(n), 0)))
	}
	// Pontaria: tiros que acertam sobre tiros dados, com volume mínimo.
	var aim *stats.Player
	aimPct := 0.0
	for _, p := range ms {
		if p.SteamCS == nil || p.SteamCS.Fun == nil {
			continue
		}
		f, h := p.SteamCS.Fun["total_shots_fired"], p.SteamCS.Fun["total_shots_hit"]
		if f >= 50000 && float64(h)/float64(f) > aimPct {
			aim, aimPct = p, float64(h)/float64(f)
		}
	}
	if aim != nil {
		add("pontaria", nb().p(aim.ID).t(" acerta %s%% dos tiros que dá, a melhor pontaria da matilha.", num(100*aimPct, 1)))
	}
	// Arma favorita fora do comum: a que mais matou não é rifle nem pistola padrão.
	common := map[string]bool{"ak47": true, "m4a1": true, "awp": true, "deagle": true, "glock": true, "hkp2000": true}
	for _, p := range ms {
		if p.SteamCS == nil || p.SteamCS.Fun == nil {
			continue
		}
		best, n := "", 0
		for w := range weaponNames {
			if x := p.SteamCS.Fun["total_kills_"+w]; x > n {
				best, n = w, x
			}
		}
		if best != "" && !common[best] && n >= 300 {
			add("arma:"+p.ID, nb().p(p.ID).t(" mata mais de %s do que de qualquer outra arma: %s kills.", weaponNames[best], num(float64(n), 0)))
		}
	}
}
