package highlight

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// O catálogo é a lista inteira de lances de uma partida, para a matilha escolher pela bot o
// que quer ver gravado. O Find escolhe só os melhores (os que saem sozinhos); aqui entra todo
// lance com alguma graça e os vacilos, que ninguém grava sozinho, mas todo mundo quer ver.

// CatalogMin é a nota mínima no catálogo: um 2K seco (2,5), ou uma kill só com detalhe que
// chama atenção (wallbang, noscope, faca, cego).
const CatalogMin = 2.5

// flashMin é quanto tempo, em segundos, o aliado precisa ficar cego para virar bang em aliado;
// selfFlashMin, quanto quem jogou precisa ficar cego com a própria flash. Abaixo disso é
// flash comum de entrada, que acontece toda hora.
const (
	flashMin     = 2.5
	selfFlashMin = 3.0
)

// Catalog devolve todos os lances da partida para quem está em pack, na ordem da partida.
func Catalog(m Match, pack map[string]bool, o Options) []Moment {
	c := o
	c.MinScore = math.Min(o.MinScore, CatalogMin)
	if c.MinScore <= 0 {
		c.MinScore = CatalogMin
	}
	c.PerMatch, c.PerPlayer = 1<<20, 1<<20
	out := append(Find(m, pack, c), Fails(m, pack, o)...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartTick < out[j].StartTick })
	return out
}

// Fails acha os vacilos da matilha: kill em aliado, morte pela própria granada (ou queda) e
// flash que cegou alguém do próprio time.
func Fails(m Match, pack map[string]bool, o Options) []Moment {
	rate := m.TickRate
	if rate <= 0 {
		rate = 64
	}
	rounds := map[int]Round{}
	for _, r := range m.Rounds {
		rounds[r.Num] = r
	}
	mapName := MapTitle(m.Map)
	title := func(s string) string { return strings.TrimSpace(mapName + " " + s) }
	var out []Moment
	add := func(mo Moment) {
		r := rounds[mo.Round]
		if r.StartTick > 0 {
			mo.StartTick = max(mo.StartTick, r.StartTick-int(rate))
		}
		if r.EndTick > 0 {
			mo.EndTick = min(mo.EndTick, r.EndTick)
		}
		if mo.EndTick <= mo.StartTick {
			return
		}
		mo.Parts = []Part{{mo.StartTick, mo.EndTick}}
		mo.Kind = KindFail
		if mo.Name == "" {
			mo.Name = m.Names[mo.Steam64]
		}
		out = append(out, mo)
	}
	pre, post := int(math.Max(o.PreRoll, 3)*rate), int(2*rate)
	for _, k := range m.Kills {
		switch {
		case k.Teamkill && k.Killer != "" && k.Killer != k.Victim && pack[k.Killer]:
			who := m.Names[k.Victim]
			t := "Matou aliado"
			if who != "" {
				t = "Matou o aliado " + who
			}
			if k.Weapon != "" {
				t += " de " + k.Weapon
			}
			add(Moment{Steam64: k.Killer, Round: k.Round, Kills: []Kill{k}, StartTick: k.Tick - pre, EndTick: k.Tick + post,
				Score: 3, Title: title(t), Tags: []string{"vacilo", "teamkill"}})
		case (k.Killer == "" || k.Killer == k.Victim) && pack[k.Victim]:
			add(Moment{Steam64: k.Victim, Round: k.Round, Kills: []Kill{k}, StartTick: k.Tick - pre, EndTick: k.Tick + int(rate),
				Score: 2.5, Title: title(selfTitle(k.Weapon)), Tags: []string{"vacilo", "suicidio"}})
		}
	}
	// Bang em aliado: a mesma flash (mesmo tick, quase) pode cegar mais de um. Vira um lance só,
	// na tela de quem ficou cego por mais tempo.
	var group []Flash
	flush := func() {
		if len(group) == 0 {
			return
		}
		worst, total, mates := group[0], 0.0, 0
		names := []string{}
		for _, f := range group {
			if f.Secs > worst.Secs {
				worst = f
			}
			total += f.Secs
			if f.Victim != f.Thrower {
				mates++
				if n := m.Names[f.Victim]; n != "" {
					names = append(names, n)
				}
			}
		}
		group = nil
		var t string
		switch {
		case mates == 0:
			t = fmt.Sprintf("Se cegou com a própria flash (%s)", secsBR(worst.Secs))
		case mates == 1 && len(names) == 1:
			t = fmt.Sprintf("Bang em aliado: %s cego por %s", names[0], secsBR(worst.Secs))
		default:
			t = fmt.Sprintf("Bang em %d aliados de uma vez", mates)
		}
		k := Kill{Tick: worst.Tick, Round: worst.Round, Killer: worst.Thrower, Victim: worst.Victim, Weapon: "Flashbang"}
		add(Moment{Steam64: worst.Thrower, Round: worst.Round, Kills: []Kill{k}, Follow: worst.Victim,
			StartTick: worst.Tick - int(2.5*rate), EndTick: worst.Tick + int((math.Min(worst.Secs, 4)+1.5)*rate),
			Score: 1 + total, Title: title(t), Tags: []string{"vacilo", "bang"}})
	}
	flashes := append([]Flash(nil), m.Flashes...)
	sort.SliceStable(flashes, func(i, j int) bool { return flashes[i].Tick < flashes[j].Tick })
	for _, f := range flashes {
		if !pack[f.Thrower] || f.Victim == f.Thrower && f.Secs < selfFlashMin {
			continue
		}
		if len(group) > 0 && (f.Thrower != group[0].Thrower || float64(f.Tick-group[0].Tick) > 0.5*rate) {
			flush()
		}
		group = append(group, f)
	}
	flush()
	return out
}

func selfTitle(weapon string) string {
	w := strings.ToLower(weapon)
	switch {
	case strings.Contains(w, "he grenade") || strings.Contains(w, "hegrenade"):
		return "Se explodiu com a própria HE"
	case strings.Contains(w, "molotov") || strings.Contains(w, "incendiary") || strings.Contains(w, "inferno"):
		return "Se queimou no próprio molotov"
	case w == "" || strings.Contains(w, "world"):
		return "Morreu sozinho"
	}
	return "Se matou com " + weapon
}

// secsBR escreve segundos com vírgula, como se fala: "3,1 s".
func secsBR(s float64) string {
	return strings.Replace(fmt.Sprintf("%.1f s", s), ".", ",", 1)
}
