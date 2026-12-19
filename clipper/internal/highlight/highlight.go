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
	// Flick é quanto a mira de quem matou girou nos 0,25 s antes da kill, em graus.
	Flick float64
	// VictimEquip é o valor do equipamento de quem morreu (eco fica abaixo de uns 1000).
	VictimEquip int
	// KillerHP é a vida de quem matou no tick da kill.
	KillerHP int
}

// Distance é a distância entre quem matou e quem morreu, em unidades do jogo.
func (k Kill) Distance() float64 {
	if k.KillerPos == (Vec{}) || k.VictimPos == (Vec{}) {
		return 0
	}
	return k.KillerPos.Sub(k.VictimPos).Len()
}

// Part é um trecho do clipe. Um lance com kills longe umas das outras vira vários trechos
// emendados, sem o tempo morto entre eles.
type Part struct {
	StartTick int
	EndTick   int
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
	// WonAt é o tick em que o round acabou (a última kill ou a bomba), quando o hino do MVP
	// começa a tocar. MVP é o steam64 do MVP do round e Music o kit de música dele (0, 1 e 2
	// são a música padrão do jogo).
	WonAt int
	MVP   string
	Music int
}

// Anthem diz se o round termina com a música própria do MVP tocando (kit de música comprado).
func (r Round) Anthem(steam64 string) bool { return r.MVP == steam64 && r.Music > 2 }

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
	// Shots são os ticks em que cada jogador da matilha atirou (sem granada, faca e zeus), em
	// ordem. O corte começa um pouco antes do primeiro tiro da troca.
	Shots map[string][]int
	// Flashes são as flashes da matilha que cegaram alguém do próprio time (ou quem jogou).
	Flashes []Flash
}

// Flash é uma flash que cegou um aliado: o bang em aliado.
type Flash struct {
	Tick    int
	Round   int
	Thrower string  // steam64 de quem jogou
	Victim  string  // steam64 de quem ficou cego (pode ser quem jogou)
	Secs    float64 // quanto tempo ficou cego
}

// Moment é um lance escolhido para virar clipe.
type Moment struct {
	Steam64   string
	Name      string
	Round     int
	Kills     []Kill
	StartTick int // onde o clipe começa (antes da primeira kill)
	EndTick   int // onde termina (depois da última kill)
	// Parts são os trechos sem o tempo morto entre as rajadas, em ordem. O quadro a quadro
	// grava só eles; a captura de tela grava a janela corrida StartTick..EndTick.
	Parts  []Part
	Score  float64
	Clutch int // 1vN ganho, 0 se não foi clutch
	Title  string
	Tags   []string
	// Anthem diz que o fim do lance foi esticado para o hino do MVP tocar.
	Anthem bool
	// Kind é KindFail no vacilo (bang em aliado, kill em aliado, se matou); vazio no lance bom.
	Kind string
	// Follow é em quem a câmera fica, quando não é quem fez o lance: no bang em aliado é a
	// tela de quem ficou cego.
	Follow string
}

// KindFail marca o vacilo.
const KindFail = "vacilo"

// Cam é o steam64 em quem a câmera fica.
func (m Moment) Cam() string {
	if m.Follow != "" {
		return m.Follow
	}
	return m.Steam64
}

// Key identifica o lance para o site não guardar duas vezes: partida, jogador e ticks.
func (m Moment) Key(matchID string) string {
	return fmt.Sprintf("%s:%s:r%d:%d", matchID, m.Steam64, m.Round, m.Kills[0].Tick)
}

// Seconds é a duração do lance em segundos: a janela corrida.
func (m Moment) Seconds(tickRate float64) float64 {
	if tickRate <= 0 {
		tickRate = 64
	}
	return float64(m.EndTick-m.StartTick) / tickRate
}

// CutSeconds é a duração só dos trechos, sem o tempo morto.
func (m Moment) CutSeconds(tickRate float64) float64 {
	if tickRate <= 0 {
		tickRate = 64
	}
	t := 0
	for _, p := range m.Parts {
		t += p.EndTick - p.StartTick
	}
	return float64(t) / tickRate
}

// Options ajusta a escolha. Os padrões valem para um clipe de site (até uns 30 s).
type Options struct {
	PreRoll    float64 `json:"pre_roll"`    // segundos antes da primeira kill
	PostRoll   float64 `json:"post_roll"`   // segundos depois da última kill
	MaxSeconds float64 `json:"max_seconds"` // duração máxima do clipe
	MinScore   float64 `json:"min_score"`   // lance abaixo disso não vira clipe
	PerMatch   int     `json:"per_match"`   // máximo de clipes por partida
	PerPlayer  int     `json:"per_player"`  // máximo de clipes por pessoa na partida
	// Gap separa o lance em trechos: kills com mais que isso de intervalo ficam em trechos
	// diferentes, e o tempo morto entre eles sai do vídeo. 0 desliga.
	Gap float64 `json:"gap"`
	// Com os tiros da pessoa, cada trecho começa Lead segundos antes do primeiro tiro da troca
	// (os tiros a até PreRoll antes da kill), mas nunca menos que MinPre antes da kill. Sem
	// tiros, começa PreRoll antes.
	Lead   float64 `json:"lead"`
	MinPre float64 `json:"min_pre"`
	// Intro é o tempo a mais no começo do lance, para a abertura em terceira pessoa.
	Intro float64 `json:"intro"`
	// Outro é o tempo a mais depois da última kill do lance, para ele respirar e o vídeo
	// escurecer devagar em vez de cortar seco (sem passar do fim do round).
	Outro float64 `json:"outro"`
	// Anthem é quanto do hino do MVP fica no fim, contado do fim do round, quando quem fez o
	// lance foi o MVP com música própria e o lance fechou o round (última kill a até Gap
	// segundos do fim). 0 desliga.
	Anthem float64 `json:"anthem"`
}

// Defaults são os ajustes de produção.
func Defaults() Options {
	return Options{PreRoll: 3, PostRoll: 2, MaxSeconds: 30, MinScore: 5, PerMatch: 4, PerPlayer: 2, Gap: 5, Lead: 1, MinPre: 1.5, Intro: 1.5, Outro: 1.5, Anthem: 6}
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
	ptFlick    = 1.0 // mira girou 30° ou mais nos 0,25 s antes da kill
	ptLong     = 0.5 // de longe (1800 unidades, uns 45 m)
	ptEntry    = 0.5 // primeira kill do round
	ptEco      = 0.5 // desconto por kill em quem estava de eco (fora dos pistol rounds)
	ptLowHP    = 1.0 // fez com 20 de vida ou menos
	ptBurst    = 1.0 // 3 kills ou mais em até 4 s
)

// Limiares dos detalhes acima.
const (
	flickDeg  = 30.0
	longDist  = 1800.0
	ecoEquip  = 1000
	lowHP     = 20
	burstSecs = 4.0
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
		if k.Flick >= flickDeg {
			s += ptFlick
		}
		if k.Distance() >= longDist {
			s += ptLong
		}
		if k.VictimEquip > 0 && k.VictimEquip < ecoEquip && !pistolRound(k.Round) {
			s -= ptEco
		}
	}
	low := false
	for _, k := range kills {
		if k.KillerHP > 0 && k.KillerHP <= lowHP {
			low = true
		}
	}
	if low {
		s += ptLowHP
	}
	if len(kills) >= 3 && float64(kills[len(kills)-1].Tick-kills[0].Tick) <= burstSecs*tickRate {
		s += ptBurst
	}
	s += multiBonus[min(len(kills), 5)]
	if clutch >= 2 {
		s += 1.5 * float64(clutch)
	}
	return s
}

// pistolRound diz se o round abre um tempo (1 e 13 no MR12), quando todo mundo está de pistola
// e kill em quem tem pouco equipamento não é eco.
func pistolRound(n int) bool { return n == 1 || n == 13 }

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
	entry := map[int]int{} // tick da primeira kill de cada round
	for _, k := range m.Kills {
		if k.Teamkill {
			continue
		}
		if t, ok := entry[k.Round]; !ok || k.Tick < t {
			entry[k.Round] = k.Tick
		}
	}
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
		if entry[g.round] == kills[0].Tick && entry[g.round] > 0 {
			score += ptEntry
		}
		if score < o.MinScore {
			continue
		}
		mo := Moment{Steam64: g.player, Name: m.Names[g.player], Round: g.round, Kills: kills, Score: score, Clutch: clutch}
		// StartTick/EndTick é a janela corrida (a captura de tela grava ela inteira); Parts são
		// os trechos sem o tempo morto (o quadro a quadro grava só eles).
		mo.StartTick, mo.EndTick = window(kills, r, rate, o)
		mo.Parts = parts(kills, m.Shots[g.player], r, rate, o)
		if mo.EndTick <= mo.StartTick || len(mo.Parts) == 0 {
			continue // kill fora do round que ela diz ser (demo com restart estranho)
		}
		if end := outroEnd(mo.Parts[len(mo.Parts)-1].EndTick, r, rate, o); end > 0 {
			mo.Parts[len(mo.Parts)-1].EndTick = end
			mo.EndTick = max(mo.EndTick, end)
		}
		if end, ok := anthemEnd(kills, g.player, r, rate, o); ok {
			last := &mo.Parts[len(mo.Parts)-1]
			last.EndTick = max(last.EndTick, end)
			mo.EndTick = max(mo.EndTick, end)
			mo.Anthem = true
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

// parts corta o lance em trechos: cada rajada de kills (kills a até Gap segundos uma da outra)
// vira um trecho de PreRoll antes a PostRoll depois. Trechos quase encostados se juntam. Se a
// soma passar de MaxSeconds, os primeiros trechos saem: o fim é onde o lance fecha.
func parts(kills []Kill, shots []int, r Round, rate float64, o Options) []Part {
	if o.Gap <= 0 {
		s, e := window(kills, r, rate, o)
		if e <= s {
			return nil
		}
		return []Part{{s, e}}
	}
	var bursts [][]Kill
	for i, k := range kills {
		if i == 0 || float64(k.Tick-kills[i-1].Tick) > o.Gap*rate {
			bursts = append(bursts, nil)
		}
		bursts[len(bursts)-1] = append(bursts[len(bursts)-1], k)
	}
	single := o
	single.MaxSeconds = 0
	var ps []Part
	for i, b := range bursts {
		s, e := window(b, r, rate, single)
		if e <= s {
			continue
		}
		s = engage(s, b[0].Tick, shots, rate, o)
		if i == 0 && o.Intro > 0 {
			s = max(s-int(o.Intro*rate), 0)
			if r.StartTick > 0 {
				s = max(s, r.StartTick-int(rate))
			}
		}
		if n := len(ps); n > 0 && s-ps[n-1].EndTick < int(1.5*rate) {
			ps[n-1].EndTick = max(ps[n-1].EndTick, e)
			continue
		}
		ps = append(ps, Part{s, e})
	}
	if o.MaxSeconds > 0 {
		maxT := int(o.MaxSeconds * rate)
		total := func() int {
			t := 0
			for _, p := range ps {
				t += p.EndTick - p.StartTick
			}
			return t
		}
		for len(ps) > 1 && total() > maxT {
			ps = ps[1:]
		}
		if len(ps) == 1 && ps[0].EndTick-ps[0].StartTick > maxT {
			ps[0].StartTick = ps[0].EndTick - maxT
		}
	}
	return ps
}

// anthemEnd é onde o lance acaba para o hino do MVP tocar: Anthem segundos depois do fim do
// round, sem passar do fim oficial dele.
func anthemEnd(kills []Kill, player string, r Round, rate float64, o Options) (int, bool) {
	if o.Anthem <= 0 || !r.Anthem(player) || r.WonAt <= 0 || len(kills) == 0 {
		return 0, false
	}
	last := kills[len(kills)-1].Tick
	if r.WonAt < last || float64(r.WonAt-last) > max(o.Gap, 3)*rate {
		return 0, false // o round acabou bem depois (bomba, tempo): o hino não é desse lance
	}
	end := r.WonAt + int(o.Anthem*rate)
	if r.EndTick > 0 {
		end = min(end, r.EndTick-int(rate/4))
	}
	return end, end > last
}

// outroEnd é o fim do lance com o Outro a mais, sem passar do fim do round. 0 se não muda.
func outroEnd(end int, r Round, rate float64, o Options) int {
	if o.Outro <= 0 {
		return 0
	}
	e := end + int(o.Outro*rate)
	if r.EndTick > 0 {
		e = min(e, r.EndTick)
	}
	if e <= end {
		return 0
	}
	return e
}

// engage acha o começo do trecho pela troca de tiro: Lead antes do primeiro tiro dado nos
// PreRoll segundos antes da kill, sem passar de MinPre antes dela. Sem tiro (faca, ou demo sem
// os tiros), fica o começo que já tinha.
func engage(start, kill int, shots []int, rate float64, o Options) int {
	if o.Lead <= 0 || len(shots) == 0 {
		return start
	}
	from := kill - int(o.PreRoll*rate)
	i := sort.SearchInts(shots, from)
	if i >= len(shots) || shots[i] > kill {
		return start
	}
	s := shots[i] - int(o.Lead*rate)
	s = max(s, from)
	return min(s, kill-int(o.MinPre*rate))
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
		{func(k Kill) bool { return k.Flick >= 60 }, "flick", "Flick"},
		{func(k Kill) bool { return k.KillerHP > 0 && k.KillerHP <= 10 }, "lowhp", "No sufoco"},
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
