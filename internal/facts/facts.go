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
		if !p.Guest {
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
		total := 0.0
		for _, e := range r.Entries {
			total += e.Value
		}
		if total >= 10 {
			add("horas_total", nb().t("A matilha somou %s h de CS2 nas últimas duas semanas.", num(total, 0)))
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

	// Carreira na Steam.
	if r := v.Ranking("hs_steam"); r != nil && len(r.Entries) > 2 {
		add("hs_steam", nb().p(r.Entries[0].ID).t(" acerta %s%% das kills na cabeça na carreira, o maior HS%% da matilha.", num(r.Entries[0].Value, 1)))
	}
	kills, withStats := 0, 0
	for _, p := range ms {
		if p.SteamHas() {
			kills += p.SteamCS.Kills
			withStats++
		}
	}
	if withStats >= 3 {
		add("kills_total", nb().t("Somando a carreira de %d pessoas da matilha na Steam, são %s kills.", withStats, num(float64(kills), 0)))
	}
	if r := v.Ranking("anos"); r != nil && len(r.Entries) > 1 {
		p := v.ByID[r.Entries[0].ID]
		add("anos", nb().p(p.ID).t(" tem a conta Steam mais antiga da matilha, criada em %d.", p.Since.Year()))
	}

	// Inventário.
	var premier []string
	maxSeasons := 0
	vet, vetYears := "", 0
	for _, p := range ms {
		if p.Inv == nil {
			continue
		}
		if n := len(p.Inv.Premier); n > maxSeasons {
			maxSeasons, premier = n, []string{p.ID}
		} else if n == maxSeasons && n > 0 {
			premier = append(premier, p.ID)
		}
		if p.Inv.Veteran > vetYears {
			vet, vetYears = p.ID, p.Inv.Veteran
		}
		if len(p.Inv.Knives) > 0 {
			add("faca:"+p.ID, nb().p(p.ID).t(" tem %s no inventário.", p.Inv.Knives[0].Name))
		}
		if len(p.Inv.Gloves) > 0 {
			add("luva:"+p.ID, nb().p(p.ID).t(" anda de %s.", p.Inv.Gloves[0].Name))
		}
	}
	if g := v.Skins; g != nil && len(g.Richest) > 1 {
		top := g.Richest[0]
		add("rico", nb().p(top.ID).t(" tem o inventário mais valioso da matilha: R$ %s em skins.", num(top.Wealth.BRL, 0)))
		if len(g.TopItems) > 0 {
			it := g.TopItems[0]
			add("item_caro", nb().t("O item mais caro da matilha é %s, de ", it.Name).p(it.Owner.ID).t(": R$ %s.", num(it.BRL, 0)))
		}
		add("skins_total", nb().t("Somando os inventários de %d pessoas, a matilha tem R$ %s em skins.", g.People, num(g.BRL, 0)))
	}
	if maxSeasons >= 2 && len(premier) <= 4 {
		b := nb()
		b.parts = append(b.parts, names(v, premier)...)
		verb := "tem"
		if len(premier) > 1 {
			verb = "têm"
		}
		add("premier", b.t(" %s medalha de %d temporadas do Premier, o máximo na matilha.", verb, maxSeasons))
	}
	if vetYears >= 5 {
		add("veterano", nb().p(vet).t(" tem a moeda de veterano de %d anos de CS.", vetYears))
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
		if other != nil && other.min >= 5*60 && other.min > 2*cs {
			add("outro:"+p.ID, nb().p(p.ID).t(" jogou %s h de %s e %s h de CS2 nas últimas duas semanas.", num(float64(other.min)/60, 0), other.name, num(float64(cs)/60, 0)))
		}
	}
	var top *gameSum
	for _, gs := range sums {
		if gs.people >= 2 && (top == nil || gs.minutes > top.minutes) {
			top = gs
		}
	}
	if top != nil && top.minutes >= 5*60 {
		add("outro_jogo", nb().t("Fora o CS2, o jogo que a matilha mais jogou nas duas semanas foi %s: %s h, de %d pessoas.", top.name, num(float64(top.minutes)/60, 0), top.people))
	}

	// Leetify.
	for _, p := range v.Available() {
		if p.Streak >= 4 {
			add("seq:"+p.ID, nb().p(p.ID).t(" está com %d vitórias seguidas.", p.Streak))
		}
		if p.Streak <= -4 {
			add("seq:"+p.ID, nb().p(p.ID).t(" vem de %d derrotas seguidas.", -p.Streak))
		}
	}
	if r := v.Ranking("aces"); r != nil && len(r.Entries) > 1 && r.Entries[0].Value >= 2 && r.Entries[0].Value > r.Entries[1].Value {
		add("aces", nb().p(r.Entries[0].ID).t(" fez %s aces nas partidas recentes, mais que todo mundo.", num(r.Entries[0].Value, 0)))
	}
	if r := v.Ranking("flash_friend"); r != nil && len(r.Entries) > 1 {
		add("flash", nb().p(r.Entries[0].ID).t(" é quem mais cega o próprio time: %s aliados por flash (Teammates Flashed per Flashbang).", num(r.Entries[0].Value, 2)))
	}
	if d := v.BestDuo(5); d != nil {
		add("dupla", nb().p(d.A).t(" e ").p(d.B).t(" ganharam %d das %d partidas que jogaram juntos.", d.Wins, d.Matches))
	}
	var bestMap *stats.GroupMap
	for i := range v.Maps {
		m := &v.Maps[i]
		if m.Matches >= 10 && (bestMap == nil || m.Wins*bestMap.Matches > bestMap.Wins*m.Matches) {
			bestMap = m
		}
	}
	if bestMap != nil {
		add("mapa", nb().t("O melhor mapa da matilha é %s: %s%% de vitória em %d partidas.", mapName(bestMap.Map), num(100*float64(bestMap.Wins)/float64(bestMap.Matches), 0), bestMap.Matches))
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

// OfTheDay é o fato do dia, o mesmo para todo mundo até a meia-noite.
func OfTheDay(list []Fact, now time.Time) (Fact, bool) {
	if len(list) == 0 {
		return Fact{}, false
	}
	h := fnv.New32a()
	h.Write([]byte(now.In(brt).Format("2006-01-02")))
	return list[int(h.Sum32()%uint32(len(list)))], true
}
