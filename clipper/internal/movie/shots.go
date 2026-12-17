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
	introSecs = 2.0  // terceira pessoa no começo
	introGap  = 0.8  // a abertura termina pelo menos isso antes da primeira kill
	slowPre   = 0.5  // câmera lenta: antes da última kill
	slowPost  = 0.5  // e depois
	minShot   = 0.25 // pedaço menor que isso é engolido pela tomada vizinha
	slowBy    = 2    // metade da velocidade
)

// povCmds põem a câmera na primeira pessoa de quem fez o lance. O modo vem antes do alvo.
var povCmds = []string{"spec_mode 1", "spec_player {slot}"}

// Direct monta as tomadas de um lance. Sem cine, é um trecho por tomada, em primeira pessoa.
// Com cine:
//   - a primeira tomada abre em terceira pessoa, se der pelo menos 1 s antes da primeira kill.
//     A câmera livre girando em volta (como no director) ficava atrás de parede nos mapas
//     apertados; a terceira pessoa do jogo desvia das paredes sozinha;
//   - a última kill sai em câmera lenta;
//   - o que sobra depois dela é em terceira pessoa, para ver quem fez.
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

	// Câmera lenta na última kill, e terceira pessoa depois dela.
	last := mo.Kills[len(mo.Kills)-1].Tick
	for i, sh := range shots {
		if last < sh.Start || last >= sh.End {
			continue
		}
		from, to := max(sh.Start, last-ticks(slowPre)), min(sh.End, last+ticks(slowPost))
		var split []Shot
		if from-sh.Start >= ticks(minShot) {
			split = append(split, Shot{Start: sh.Start, End: from})
		} else {
			from = sh.Start
		}
		if sh.End-to < ticks(minShot) {
			to = sh.End
		}
		split = append(split, Shot{Start: from, End: to, Slow: slowBy})
		if to < sh.End {
			split = append(split, Shot{Start: to, End: sh.End, Cams: chase(to)})
		}
		shots = append(shots[:i], append(split, shots[i+1:]...)...)
		break
	}

	// Abertura em terceira pessoa.
	first := &shots[0]
	end := min(first.Start+ticks(introSecs), mo.Kills[0].Tick-ticks(introGap), first.End)
	if end-first.Start >= ticks(1) {
		cams := append([]Action{}, chase(first.Start)...)
		for _, c := range povCmds {
			cams = append(cams, Action{end, c})
		}
		first.Cams = append(cams, first.Cams...)
	}
	return shots
}

// chase põe a câmera em terceira pessoa atrás de quem fez o lance, a partir do tick t.
func chase(t int) []Action { return []Action{{t, "spec_mode 3"}, {t, "spec_player {slot}"}} }
