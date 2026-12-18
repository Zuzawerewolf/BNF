package movie

import (
	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
)

// Shot é uma tomada: um trecho da demo gravado de uma vez, com a velocidade e as trocas de
// câmera dele. Cada tomada é uma sequência do plugin e um vídeo; o lance é a emenda delas.
type Shot struct {
	Start, End int
	// Slow é quantas vezes mais devagar a tomada sai (1 ou 0 é normal). O jogo renderiza Slow
	// vezes mais quadros por segundo de jogo e o som é esticado no encode.
	Slow int
	// Cams são os comandos de câmera por tick; os do tick Start (ou antes) valem desde o
	// primeiro quadro. {slot} vira o slot da pessoa.
	Cams []Action
}

// Tempos da câmera do quadro a quadro, em segundos.
const (
	// A mira de quem jogou é a protagonista, como nos replays das transmissões: a terceira pessoa
	// só abre (curta e longe da primeira kill, para a mira chegando no inimigo aparecer) e
	// fecha quando sobra tempo (o hino do MVP).
	introSecs = 1.0  // terceira pessoa no começo
	introMin  = 0.6  // abertura mais curta que isso não entra
	introGap  = 1.5  // a abertura termina pelo menos isso antes da primeira kill
	outroPOV  = 1.0  // depois da última kill fica na mira por isso antes da terceira pessoa
	outroMin  = 2.0  // e só vai para a terceira pessoa se sobrar pelo menos isso
	slowPre   = 0.5  // câmera lenta: antes da última kill
	slowPost  = 0.5  // e depois
	minShot   = 0.25 // pedaço menor que isso é engolido pela tomada vizinha
	slowBy    = 2    // metade da velocidade
	maxSlows  = 3    // no máximo isso de câmeras lentas por lance, contando a última kill
)

// special diz se a kill merece câmera lenta mesmo no meio do lance: as que fazem a gente
// voltar o vídeo (noscope, pela parede, pela smoke, no pulo, flick grande, tiro de longe).
func special(k highlight.Kill) bool {
	return k.NoScope || k.Wallbang || k.Smoke || k.InAir || k.Flick >= 60 || k.Distance() >= 2500
}

// povCmds põem a câmera na primeira pessoa de quem fez o lance. O modo vem antes do alvo.
var povCmds = []string{"spec_mode 1", "spec_player {slot}"}

// Direct monta as tomadas de um lance. Sem cine, é um trecho por tomada, em primeira pessoa.
// Com cine:
//   - a primeira tomada abre em terceira pessoa por até 1 s, se der antes da primeira kill.
//     A câmera livre girando em volta (como no director) ficava atrás de parede nos mapas
//     apertados; a terceira pessoa do jogo desvia das paredes sozinha;
//   - a última kill sai em câmera lenta;
//   - o que sobra depois dela fica na mira; só com bastante sobra (o hino do MVP) passa para
//     a terceira pessoa, 1 s depois da kill.
func Direct(m highlight.Match, mo highlight.Moment, cine bool) []Shot {
	rate := m.TickRate
	if rate <= 0 {
		rate = 64
	}
	parts := mo.Parts
	if len(parts) == 0 {
		parts = []highlight.Part{{StartTick: mo.StartTick, EndTick: mo.EndTick}}
	}
	var shots []Shot
	for _, p := range parts {
		shots = append(shots, Shot{Start: p.StartTick, End: p.EndTick})
	}
	if !cine || len(mo.Kills) == 0 {
		return shots
	}
	ticks := func(s float64) int { return int(s * rate) }

	// Câmera lenta na última kill (com terceira pessoa depois dela) e nas especiais do meio.
	last := mo.Kills[len(mo.Kills)-1].Tick
	slows := []int{last}
	for i := len(mo.Kills) - 2; i >= 0 && len(slows) < maxSlows; i-- {
		if special(mo.Kills[i]) {
			slows = append(slows, mo.Kills[i].Tick)
		}
	}
	for _, at := range slows { // da última para a primeira: cada corte não mexe nos de antes
		for i, sh := range shots {
			if at < sh.Start || at >= sh.End || sh.Slow > 1 {
				continue
			}
			var after []Action
			if at == last {
				after = chase(0)
			}
			shots = append(shots[:i], append(slowDown(sh, at, ticks, after), shots[i+1:]...)...)
			break
		}
	}

	// Abertura em terceira pessoa.
	first := &shots[0]
	end := min(first.Start+ticks(introSecs), mo.Kills[0].Tick-ticks(introGap), first.End)
	if end-first.Start >= ticks(introMin) {
		cams := append([]Action{}, chase(first.Start)...)
		for _, c := range povCmds {
			cams = append(cams, Action{end, c})
		}
		first.Cams = append(cams, first.Cams...)
	}
	return shots
}

// slowDown parte a tomada em volta do tick at: o que vem antes, a lenta (slowPre antes e
// slowPost depois) e o resto, que ganha as câmeras after (com o tick trocado pelo começo dele).
// Pedaço menor que minShot vai junto com a lenta.
func slowDown(sh Shot, at int, ticks func(float64) int, after []Action) []Shot {
	from, to := max(sh.Start, at-ticks(slowPre)), min(sh.End, at+ticks(slowPost))
	var out []Shot
	if from-sh.Start >= ticks(minShot) {
		out = append(out, Shot{Start: sh.Start, End: from, Cams: sh.Cams})
	} else {
		from = sh.Start
	}
	if sh.End-to < ticks(minShot) {
		to = sh.End
	}
	slow := Shot{Start: from, End: to, Slow: slowBy}
	if from == sh.Start {
		slow.Cams = sh.Cams
	}
	out = append(out, slow)
	if to < sh.End {
		rest := Shot{Start: to, End: sh.End}
		if at := at + ticks(outroPOV); len(after) > 0 && sh.End-at >= ticks(outroMin-outroPOV) && at > to {
			for _, a := range after {
				rest.Cams = append(rest.Cams, Action{at, a.Cmd})
			}
		}
		out = append(out, rest)
	}
	return out
}

// chase põe a câmera em terceira pessoa atrás de quem fez o lance, a partir do tick t.
func chase(t int) []Action { return []Action{{t, "spec_mode 3"}, {t, "spec_player {slot}"}} }
