package movie

import (
	"sort"
	"strings"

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
	// A tela de quem jogou (a mira) é o clipe inteiro, como nos replays das transmissões. A
	// terceira pessoa só aparece em volta das kills de granada e de faca, que se veem melhor de
	// fora (ver closeUp).
	closeUpPre  = 0.75 // terceira pessoa antes da kill de granada ou faca
	closeUpPost = 0.75 // e depois
	slowPre     = 0.5  // câmera lenta: antes da última kill
	slowPost    = 0.5  // e depois
	minShot     = 0.25 // pedaço menor que isso é engolido pela tomada vizinha
	slowBy      = 2    // metade da velocidade
	maxSlows    = 3    // no máximo isso de câmeras lentas por lance, contando a última kill
)

// closeUp diz se a kill fica melhor em terceira pessoa: granada (a explosão, o fogo) e faca.
func closeUp(k highlight.Kill) bool {
	w := strings.ToLower(k.Weapon)
	for _, s := range []string{"grenade", "molotov", "incendiary", "knife", "bayonet", "karambit", "dagger"} {
		if strings.Contains(w, s) {
			return true
		}
	}
	return false
}

// special diz se a kill merece câmera lenta mesmo no meio do lance: as que fazem a gente
// voltar o vídeo (noscope, pela parede, pela smoke, no pulo, flick grande, tiro de longe).
func special(k highlight.Kill) bool {
	return k.NoScope || k.Wallbang || k.Smoke || k.InAir || k.Flick >= 60 || k.Distance() >= 2500
}

// povCmds põem a câmera na primeira pessoa de quem fez o lance. O modo vem antes do alvo.
var povCmds = []string{"spec_mode 1", "spec_player {slot}"}

// Direct monta as tomadas de um lance, todas na tela (primeira pessoa) de quem fez. Com cine:
//   - a última kill sai em câmera lenta, e as especiais do meio também (até maxSlows);
//   - as kills de granada e de faca ganham terceira pessoa em volta delas.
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
			shots = append(shots[:i], append(slowDown(sh, at, ticks), shots[i+1:]...)...)
			break
		}
	}

	// Terceira pessoa em volta das kills de granada e de faca. Cada tomada que cruza o trecho
	// ganha a troca no começo dela (ou no começo do trecho) e a volta para a tela da pessoa.
	for _, k := range mo.Kills {
		if !closeUp(k) {
			continue
		}
		from, to := k.Tick-ticks(closeUpPre), k.Tick+ticks(closeUpPost)
		for i := range shots {
			sh := &shots[i]
			if to <= sh.Start || from >= sh.End {
				continue
			}
			sh.Cams = append(sh.Cams, chase(max(from, sh.Start))...)
			if to < sh.End {
				for _, c := range povCmds {
					sh.Cams = append(sh.Cams, Action{to, c})
				}
			}
			sort.SliceStable(sh.Cams, func(a, b int) bool { return sh.Cams[a].Tick < sh.Cams[b].Tick })
		}
	}
	return shots
}

// slowDown parte a tomada em volta do tick at: o que vem antes, a lenta (slowPre antes e
// slowPost depois) e o resto.
// Pedaço menor que minShot vai junto com a lenta.
func slowDown(sh Shot, at int, ticks func(float64) int) []Shot {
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
		out = append(out, rest)
	}
	return out
}

// chase põe a câmera em terceira pessoa atrás de quem fez o lance, a partir do tick t.
func chase(t int) []Action { return []Action{{t, "spec_mode 3"}, {t, "spec_player {slot}"}} }
