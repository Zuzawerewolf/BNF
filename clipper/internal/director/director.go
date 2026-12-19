// Package director transforma um lance num roteiro de comandos de console, com o tempo de cada
// um contado do instante em que a demo volta a andar.
//
// Estilos:
//   - "pov": o clipe inteiro na visão de quem fez o lance, como um clipe de jogo comum.
//   - "cine": abre com uma câmera livre girando em volta da pessoa, corta para a visão dela
//     na ação e fecha com a última kill em câmera lenta.
//
// O CS2 não tem caminho de câmera pronto como o HLAE no Windows, então a câmera livre anda
// por spec_goto várias vezes por segundo, com as posições suavizadas (Catmull-Rom) a partir da
// trilha que o parse guardou. Os comandos exatos ficam na configuração (Commands), porque
// mudam entre versões do CS2 e precisam ser conferidos no servidor.
package director

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
)

// Commands são os modelos de comando. {accountid}, {steam64}, {name}, {x} {y} {z} {pitch}
// {yaw} e {scale} são trocados pelo valor.
type Commands struct {
	// Spectate segue a pessoa (padrão: spec_player "{name}", com o nome dela dentro da demo;
	// o CS2 de 2026 não tem mais spec_player_by_accountid).
	Spectate string `json:"spectate"`
	// POV põe a câmera nos olhos de quem está sendo seguido (padrão: spec_mode 2; no CS2 o 2 é
	// primeira pessoa, o 3 a câmera atrás e o 4 a câmera livre, diferente do CS:GO).
	POV string `json:"pov"`
	// Free solta a câmera (padrão: spec_mode 4).
	Free string `json:"free"`
	// Goto põe a câmera livre num ponto, olhando numa direção.
	Goto string `json:"goto"`
	// Timescale muda a velocidade da demo.
	Timescale string `json:"timescale"`
}

func DefaultCommands() Commands {
	return Commands{
		Spectate:  `spec_player "{name}"`,
		POV:       "spec_mode 2",
		Free:      "spec_mode 4",
		Goto:      "spec_goto {x} {y} {z} {pitch} {yaw}",
		Timescale: "demo_timescale {scale}",
	}
}

func (c Commands) withDefaults() Commands {
	d := DefaultCommands()
	if c.Spectate == "" {
		c.Spectate = d.Spectate
	}
	if c.POV == "" {
		c.POV = d.POV
	}
	if c.Free == "" {
		c.Free = d.Free
	}
	if c.Goto == "" {
		c.Goto = d.Goto
	}
	if c.Timescale == "" {
		c.Timescale = d.Timescale
	}
	return c
}

// Options ajusta o roteiro.
type Options struct {
	Style    string  `json:"style"`     // "pov" ou "cine"
	Hz       float64 `json:"hz"`        // quantos spec_goto por segundo na câmera livre (padrão 32)
	Intro    float64 `json:"intro"`     // segundos de câmera girando no começo (cine; padrão 2,5)
	Slow     float64 `json:"slow"`      // velocidade da câmera lenta na última kill (cine; padrão 0,4)
	SlowSpan float64 `json:"slow_span"` // segundos de jogo em câmera lenta em volta da última kill (padrão 0,8)
	Radius   float64 `json:"radius"`    // raio da volta em unidades (padrão 170)
	Height   float64 `json:"height"`    // altura da câmera sobre os pés (padrão 90)
}

func (o Options) withDefaults() Options {
	if o.Style == "" {
		o.Style = "pov"
	}
	if o.Hz <= 0 {
		o.Hz = 32
	}
	if o.Intro <= 0 {
		o.Intro = 2.5
	}
	if o.Slow <= 0 || o.Slow > 1 {
		o.Slow = 0.4
	}
	if o.SlowSpan <= 0 {
		o.SlowSpan = 0.8
	}
	if o.Radius <= 0 {
		o.Radius = 170
	}
	if o.Height <= 0 {
		o.Height = 90
	}
	return o
}

// Cue é um grupo de comandos para mandar At depois do demo_resume.
type Cue struct {
	At   time.Duration
	Cmds []string
}

// Script é o roteiro de um lance.
type Script struct {
	StartTick int           // onde a demo para antes de gravar
	Setup     []string      // comandos com a demo parada, antes de gravar
	Cues      []Cue         // em ordem de At
	Length    time.Duration // tempo de relógio do clipe (com câmera lenta, maior que o de jogo)
}

const steamBase = 76561197960265728

func accountID(steam64 string) string {
	n, err := strconv.ParseUint(steam64, 10, 64)
	if err != nil || n < steamBase {
		return "0"
	}
	return strconv.FormatUint(n-steamBase, 10)
}

// consoleName devolve o nome se ele for seguro dentro de aspas no console do jogo. O nome vem da
// demo, e qualquer um da partida escolhe o seu: aspas, ; ou caractere de controle emendariam
// outro comando. Nesse caso devolve "" e o roteiro não troca de alvo.
func consoleName(n string) string {
	if n == "" || len(n) > 64 || strings.ContainsAny(n, "\";") {
		return ""
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	return n
}

func fill(tmpl string, vars map[string]string) string {
	for k, v := range vars {
		tmpl = strings.ReplaceAll(tmpl, "{"+k+"}", v)
	}
	return tmpl
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

// segment é um trecho de ticks tocado a uma velocidade.
type segment struct {
	from, to int
	scale    float64
}

// clock converte tick em tempo de relógio, contando a câmera lenta.
type clock struct {
	start int
	rate  float64
	segs  []segment
}

func (c clock) at(tick int) time.Duration {
	var s float64
	t := c.start
	for _, g := range c.segs {
		if tick <= g.from {
			break
		}
		if t < g.from {
			s += float64(g.from-t) / c.rate
			t = g.from
		}
		end := min(tick, g.to)
		s += float64(end-t) / c.rate / g.scale
		t = end
	}
	if tick > t {
		s += float64(tick-t) / c.rate
	}
	return time.Duration(s * float64(time.Second))
}

// Plan monta o roteiro de um lance.
func Plan(m highlight.Match, mo highlight.Moment, cmds Commands, o Options) Script {
	cmds = cmds.withDefaults()
	o = o.withDefaults()
	rate := m.TickRate
	if rate <= 0 {
		rate = 64
	}
	name := consoleName(m.Names[mo.Cam()])
	if name == "" && mo.Follow == "" {
		name = consoleName(mo.Name)
	}
	who := map[string]string{"accountid": accountID(mo.Cam()), "steam64": mo.Cam(), "name": name}
	// O modo vem antes do alvo: na câmera livre o CS2 ignora o spec_player, e o spec_mode 2
	// depois dela volta para o alvo anterior.
	pov := []string{cmds.POV}
	if spec := fill(cmds.Spectate, who); spec != "" && !(name == "" && strings.Contains(cmds.Spectate, "{name}")) {
		pov = []string{cmds.POV, spec}
	}
	sc := Script{StartTick: mo.StartTick}
	ck := clock{start: mo.StartTick, rate: rate}

	if o.Style != "cine" || len(m.Tracks[mo.Cam()]) < 2 {
		sc.Setup = append([]string{fill(cmds.Timescale, map[string]string{"scale": "1"})}, pov...)
		sc.Cues = []Cue{{At: 0, Cmds: pov}} // de novo: o jogo às vezes troca o alvo no resume
		sc.Length = ck.at(mo.EndTick)
		return sc
	}

	// Câmera lenta em volta da última kill.
	last := mo.Kills[len(mo.Kills)-1].Tick
	half := int(o.SlowSpan * rate / 2)
	slow := segment{from: max(mo.StartTick, last-half), to: min(mo.EndTick, last+half), scale: o.Slow}
	ck.segs = []segment{slow}

	introEnd := min(mo.StartTick+int(o.Intro*rate), mo.Kills[0].Tick-int(0.6*rate))
	sc.Setup = []string{fill(cmds.Timescale, map[string]string{"scale": "1"})}
	if introEnd > mo.StartTick {
		sc.Setup = append(sc.Setup, cmds.Free)
		step := max(1, int(rate/o.Hz))
		first := true
		for t := mo.StartTick; t <= introEnd; t += step {
			pos, yaw, pitch := orbit(m.Tracks[mo.Cam()], t, mo.StartTick, introEnd, o)
			c := fill(cmds.Goto, map[string]string{"x": num(pos.X), "y": num(pos.Y), "z": num(pos.Z),
				"pitch": num(pitch), "yaw": num(yaw)})
			if first {
				sc.Setup = append(sc.Setup, c)
				first = false
			}
			sc.Cues = append(sc.Cues, Cue{At: ck.at(t), Cmds: []string{c}})
		}
		sc.Cues = append(sc.Cues, Cue{At: ck.at(introEnd), Cmds: pov})
	} else {
		sc.Setup = append(sc.Setup, pov...)
	}
	sc.Cues = append(sc.Cues,
		Cue{At: ck.at(slow.from), Cmds: []string{fill(cmds.Timescale, map[string]string{"scale": num(o.Slow)})}},
		Cue{At: ck.at(slow.to), Cmds: []string{fill(cmds.Timescale, map[string]string{"scale": "1"})}},
	)
	sort.SliceStable(sc.Cues, func(i, j int) bool { return sc.Cues[i].At < sc.Cues[j].At })
	sc.Length = ck.at(mo.EndTick)
	return sc
}

// orbit dá o ponto da câmera no tick t: meia volta em torno da pessoa durante a intro,
// aproximando aos poucos, sempre olhando para a cabeça dela.
func orbit(track []highlight.Sample, t, from, to int, o Options) (highlight.Vec, float64, float64) {
	target := follow(track, t).Up(56)
	p := 0.0
	if to > from {
		p = float64(t-from) / float64(to-from)
	}
	p = smooth(p)
	base := yawAt(track, from) + 180 // começa de frente para a pessoa
	ang := (base - 150 + 150*p) * math.Pi / 180
	r := o.Radius * (1.35 - 0.35*p)
	cam := highlight.Vec{X: target.X + r*math.Cos(ang), Y: target.Y + r*math.Sin(ang), Z: target.Z - 56 + o.Height + 30*(1-p)}
	yaw, pitch := lookAt(cam, target)
	return cam, yaw, pitch
}

func smooth(p float64) float64 { return p * p * (3 - 2*p) }

// lookAt dá yaw e pitch (no jeito do Source: pitch positivo olha para baixo) de a para b.
func lookAt(a, b highlight.Vec) (yaw, pitch float64) {
	d := b.Sub(a)
	yaw = math.Atan2(d.Y, d.X) * 180 / math.Pi
	pitch = -math.Atan2(d.Z, math.Hypot(d.X, d.Y)) * 180 / math.Pi
	return yaw, pitch
}

func yawAt(track []highlight.Sample, t int) float64 {
	i := sort.Search(len(track), func(i int) bool { return track[i].Tick >= t })
	if i >= len(track) {
		i = len(track) - 1
	}
	return track[i].Yaw
}

// follow dá a posição suavizada da pessoa no tick t (Catmull-Rom entre as amostras).
func follow(track []highlight.Sample, t int) highlight.Vec {
	n := len(track)
	if n == 0 {
		return highlight.Vec{}
	}
	i := sort.Search(n, func(i int) bool { return track[i].Tick > t }) - 1
	if i < 0 {
		return track[0].Pos
	}
	if i >= n-1 {
		return track[n-1].Pos
	}
	p0, p1, p2, p3 := track[max(i-1, 0)].Pos, track[i].Pos, track[i+1].Pos, track[min(i+2, n-1)].Pos
	u := float64(t-track[i].Tick) / float64(track[i+1].Tick-track[i].Tick)
	return catmull(p0, p1, p2, p3, u)
}

func catmull(p0, p1, p2, p3 highlight.Vec, u float64) highlight.Vec {
	u2, u3 := u*u, u*u*u
	f := func(a, b, c, d float64) float64 {
		return 0.5 * (2*b + (c-a)*u + (2*a-5*b+4*c-d)*u2 + (3*b-a-3*c+d)*u3)
	}
	return highlight.Vec{X: f(p0.X, p1.X, p2.X, p3.X), Y: f(p0.Y, p1.Y, p2.Y, p3.Y), Z: f(p0.Z, p1.Z, p2.Z, p3.Z)}
}

// String mostra o roteiro de um jeito legível, para o "bnf-clipper demo --script".
func (s Script) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "demo_gototick %d (parada)\n", s.StartTick)
	for _, c := range s.Setup {
		fmt.Fprintf(&b, "  setup  %s\n", c)
	}
	for _, c := range s.Cues {
		fmt.Fprintf(&b, "  %6.2fs %s\n", c.At.Seconds(), strings.Join(c.Cmds, "; "))
	}
	fmt.Fprintf(&b, "  %6.2fs fim\n", s.Length.Seconds())
	return b.String()
}
