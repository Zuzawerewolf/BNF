// Package highlight acha os lances que valem clipe numa partida: multikill, clutch, wallbang,
// noscope, kill pela smoke, cego ou no ar. A conta é fixa e explicável, como a Nota do Grupo:
// cada kill vale pontos, os detalhes somam, e kill em sequência ganha bônus.
//
// O pacote separa a leitura da demo (parse.go, com o demoinfocs) da escolha (Find), que
// trabalha só com os dados da partida e é testada sem demo nenhuma.
package highlight

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Vec é uma posição no mapa, em unidades do jogo.
type Vec struct{ X, Y, Z float64 }

func (a Vec) Sub(b Vec) Vec       { return Vec{a.X - b.X, a.Y - b.Y, a.Z - b.Z} }
func (a Vec) Add(b Vec) Vec       { return Vec{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func (a Vec) Scale(k float64) Vec { return Vec{a.X * k, a.Y * k, a.Z * k} }
func (a Vec) Len() float64        { return math.Sqrt(a.X*a.X + a.Y*a.Y + a.Z*a.Z) }
func (a Vec) Up(h float64) Vec    { return Vec{a.X, a.Y, a.Z + h} }

// Lerp anda de a até b: t=0 é a, t=1 é b.
func Lerp(a, b Vec, t float64) Vec { return a.Add(b.Sub(a).Scale(t)) }

// Kill é uma kill da partida, já com o que interessa para o clipe.
type Kill struct {
	Tick     int    // tick do jogo (o que o demo_gototick usa)
	Round    int    // round, começando em 1
	Killer   string // steam64
	Victim   string // steam64
	Weapon   string // nome da arma como o jogo mostra (AK-47, AWP...)
	Headshot bool
	Wallbang bool
	NoScope  bool
	Smoke    bool // kill através da smoke
	Blind    bool // quem matou estava cego
	InAir    bool // quem matou estava no ar
	Teamkill bool
	// Posições e mira de quem matou e de quem morreu no tick da kill, para a câmera.
	KillerPos, VictimPos Vec
	KillerYaw            float64
}

// Round é um round da partida.
type Round struct {
	Num        int
	StartTick  int    // fim do freezetime
	EndTick    int    // fim oficial do round
	Winner     string // "T" ou "CT"; vazio em empate ou round cortado
	ClutchBy   string // steam64 de quem ganhou o round sozinho
	ClutchVs   int    // contra quantos estava quando ficou sozinho
	ClutchSide string
}

// Sample é a posição de alguém num tick, para a câmera cinematográfica seguir a pessoa.
type Sample struct {
	Tick     int
	Pos      Vec
	Yaw      float64
	Pitch    float64
	Alive    bool
	Airborne bool
}

// Match é o que a escolha precisa saber da partida.
type Match struct {
	Map      string
	TickRate float64
	Names    map[string]string // steam64 -> nick na partida
	// Slots é o número de cada pessoa para o spec_player do CS2 (o EntityID do controller).
	Slots  map[string]int
	Side   map[int]map[string]string
	Kills  []Kill
	Rounds []Round
	// Tracks guarda as posições de cada jogador da matilha a cada poucos ticks.
	Tracks map[string][]Sample
}

// Moment é um lance escolhido para virar clipe.
type Moment struct {
	Steam64   string
	Name      string
	Round     int
	Kills     []Kill
	StartTick int // onde o clipe começa (antes da primeira kill)
	EndTick   int // onde termina (depois da última kill)
	Score     float64
	Clutch    int // 1vN ganho, 0 se não foi clutch
	Title     string
	Tags      []string
}

// Key identifica o lance para o site não guardar duas vezes: partida, jogador e ticks.
func (m Moment) Key(matchID string) string {
	return fmt.Sprintf("%s:%s:r%d:%d", matchID, m.Steam64, m.Round, m.Kills[0].Tick)
}

// Seconds é a duração do lance em segundos.
func (m Moment) Seconds(tickRate float64) float64 {
	if tickRate <= 0 {
		tickRate = 64
	}
	return float64(m.EndTick-m.StartTick) / tickRate
}

// Options ajusta a escolha. Os padrões valem para um clipe de site (até uns 30 s).
type Options struct {
	PreRoll    float64 `json:"pre_roll"`    // segundos antes da primeira kill
	PostRoll   float64 `json:"post_roll"`   // segundos depois da última kill
	MaxSeconds float64 `json:"max_seconds"` // duração máxima do clipe
	MinScore   float64 `json:"min_score"`   // lance abaixo disso não vira clipe
	PerMatch   int     `json:"per_match"`   // máximo de clipes por partida
	PerPlayer  int     `json:"per_player"`  // máximo de clipes por pessoa na partida
}

// Defaults são os ajustes de produção.
func Defaults() Options {
	return Options{PreRoll: 4, PostRoll: 2.5, MaxSeconds: 30, MinScore: 5, PerMatch: 4, PerPlayer: 2}
}

// Pontos de cada detalhe. Um 3k simples dá 3 + 2 = 5, o mínimo para virar clipe.
const (
	ptKill     = 1.0
	ptHead     = 0.3
	ptWall     = 1.5
	ptNoScope  = 2.0
	ptSmoke    = 1.0
	ptBlind    = 1.5
	ptInAir    = 1.5
	ptFast     = 0.5 // kill até 1,5 s depois da anterior
	ptKnife    = 2.5
	ptDeagleHS = 0.5
)

var multiBonus = map[int]float64{2: 0.5, 3: 2, 4: 4.5, 5: 9}

// Score dá a nota de uma sequência de kills de uma pessoa num round. clutch é o N do 1vN ganho.
func Score(kills []Kill, clutch int, tickRate float64) float64 {
	if tickRate <= 0 {
		tickRate = 64
	}
	s := 0.0
	for i, k := range kills {
		s += ptKill
		if k.Headshot {
			s += ptHead
			if strings.EqualFold(k.Weapon, "Desert Eagle") {
				s += ptDeagleHS
			}
		}
		if k.Wallbang {
			s += ptWall
		}
		if k.NoScope {
			s += ptNoScope
		}
		if k.Smoke {
			s += ptSmoke
		}
		if k.Blind {
			s += ptBlind
		}
		if k.InAir {
			s += ptInAir
		}
		if isKnife(k.Weapon) {
			s += ptKnife
		}
		if i > 0 && float64(k.Tick-kills[i-1].Tick) <= 1.5*tickRate {
			s += ptFast
		}
	}
	s += multiBonus[min(len(kills), 5)]
	if clutch >= 2 {
		s += 1.5 * float64(clutch)
	}
	return s
}

func isKnife(w string) bool {
	w = strings.ToLower(w)
	return strings.Contains(w, "knife") || strings.Contains(w, "faca") || strings.Contains(w, "bayonet") ||
		strings.Contains(w, "karambit") || strings.Contains(w, "daggers")
}

// Find escolhe os lances da partida para quem está em pack (steam64 da matilha).
func Find(m Match, pack map[string]bool, o Options) []Moment {
	rate := m.TickRate
	if rate <= 0 {
		rate = 64
	}
	rounds := map[int]Round{}
	for _, r := range m.Rounds {
		rounds[r.Num] = r
	}
	type key struct {
		round  int
		player string
	}
	groups := map[key][]Kill{}
	for _, k := range m.Kills {
		if k.Teamkill || k.Killer == "" || k.Killer == k.Victim || !pack[k.Killer] {
			continue
		}
		groups[key{k.Round, k.Killer}] = append(groups[key{k.Round, k.Killer}], k)
	}
	var out []Moment
	for g, kills := range groups {
		sort.Slice(kills, func(i, j int) bool { return kills[i].Tick < kills[j].Tick })
		r := rounds[g.round]
		clutch := 0
		if r.ClutchBy == g.player && r.ClutchVs >= 2 {
			clutch = r.ClutchVs
		}
		score := Score(kills, clutch, rate)
		if score < o.MinScore {
			continue
		}
		mo := Moment{Steam64: g.player, Name: m.Names[g.player], Round: g.round, Kills: kills, Score: score, Clutch: clutch}
		mo.StartTick, mo.EndTick = window(kills, r, rate, o)
		if mo.EndTick <= mo.StartTick {
			continue // kill fora do round que ela diz ser (demo com restart estranho)
		}
		mo.Title, mo.Tags = Title(m.Map, kills, clutch)
		out = append(out, mo)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Kills[0].Tick < out[j].Kills[0].Tick
	})
	var picked []Moment
	per := map[string]int{}
	for _, mo := range out {
		if len(picked) >= o.PerMatch {
			break
		}
		if per[mo.Steam64] >= o.PerPlayer {
			continue
		}
		per[mo.Steam64]++
		picked = append(picked, mo)
	}
	// Na ordem da partida, para gravar tudo numa passada só pela demo.
	sort.Slice(picked, func(i, j int) bool { return picked[i].StartTick < picked[j].StartTick })
	return picked
}

// window corta o clipe: um pouco antes da primeira kill até um pouco depois da última, sem
// passar de MaxSeconds (aí fica com o fim, que é onde a sequência fecha) e sem sair do round.
func window(kills []Kill, r Round, rate float64, o Options) (int, int) {
	first, last := kills[0].Tick, kills[len(kills)-1].Tick
	start := first - int(o.PreRoll*rate)
	end := last + int(o.PostRoll*rate)
	if maxT := int(o.MaxSeconds * rate); o.MaxSeconds > 0 && end-start > maxT {
		start = end - maxT
	}
	if r.StartTick > 0 && start < r.StartTick-int(rate) {
		start = r.StartTick - int(rate)
	}
	if r.EndTick > 0 && end > r.EndTick {
		end = r.EndTick
	}
	if end <= last {
		end = last + int(rate/2)
	}
	return max(start, 0), end
}

// Title escreve o título do clipe no estilo curto do Allstar ("Mirage AK-47 4K").
func Title(gameMap string, kills []Kill, clutch int) (string, []string) {
	var tags []string
	n := len(kills)
	weapon := mainWeapon(kills)
	parts := []string{}
	if name := MapTitle(gameMap); name != "" {
		parts = append(parts, name)
	}
	if weapon != "" {
		parts = append(parts, weapon)
	}
	switch {
	case n >= 5:
		parts = append(parts, "Ace")
		tags = append(tags, "ace")
	case n >= 2:
		parts = append(parts, fmt.Sprintf("%dK", n))
	}
	if clutch >= 2 {
		parts = append(parts, fmt.Sprintf("1V%d Clutch", clutch))
		tags = append(tags, "clutch")
	}
	extra := []struct {
		on  func(Kill) bool
		tag string
		lbl string
	}{
		{func(k Kill) bool { return k.NoScope }, "noscope", "Noscope"},
		{func(k Kill) bool { return k.Wallbang }, "wallbang", "Wallbang"},
		{func(k Kill) bool { return k.Smoke }, "smoke", "Pela smoke"},
		{func(k Kill) bool { return k.InAir }, "jump", "No pulo"},
		{func(k Kill) bool { return k.Blind }, "blind", "Cego"},
		{func(k Kill) bool { return isKnife(k.Weapon) }, "knife", "Faca"},
	}
	for _, e := range extra {
		for _, k := range kills {
			if e.on(k) {
				parts = append(parts, e.lbl)
				tags = append(tags, e.tag)
				break
			}
		}
	}
	hs := 0
	for _, k := range kills {
		if k.Headshot {
			hs++
		}
	}
	if n >= 3 && hs == n {
		parts = append(parts, "Só HS")
		tags = append(tags, "hs")
	}
	return strings.Join(parts, " "), tags
}

// mainWeapon é a arma da maioria das kills; empate fica com a da última.
func mainWeapon(kills []Kill) string {
	count := map[string]int{}
	best, bestN := "", 0
	for _, k := range kills {
		if k.Weapon == "" {
			continue
		}
		count[k.Weapon]++
		if count[k.Weapon] >= bestN {
			best, bestN = k.Weapon, count[k.Weapon]
		}
	}
	return best
}

// MapTitle é o nome do mapa para o título (de_dust2 -> Dust 2).
func MapTitle(m string) string {
	m = strings.ToLower(m)
	for _, p := range []string{"de_", "cs_", "ar_", "dz_"} {
		m = strings.TrimPrefix(m, p)
	}
	names := map[string]string{"dust2": "Dust 2", "mirage": "Mirage", "inferno": "Inferno", "nuke": "Nuke", "ancient": "Ancient",
		"anubis": "Anubis", "overpass": "Overpass", "train": "Train", "vertigo": "Vertigo", "cache": "Cache", "office": "Office", "italy": "Italy"}
	if n, ok := names[m]; ok {
		return n
	}
	if m == "" {
		return ""
	}
	return strings.ToUpper(m[:1]) + m[1:]
}
