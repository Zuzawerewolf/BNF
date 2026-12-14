package stats

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Zuzawerewolf/BNF/internal/store"
)

// Detecção automática de cheater: Preaim, Time to Damage (da partida) ou nota de Aim (do perfil).
// Vale para quem está na partida completa (/v2/matches), não é da matilha e jogou no time
// adversário (store.CheatPool): quem está no friends.json nunca é suspeito, nem com esses números,
// e quem jogou do lado da matilha também não, convidado incluído. Mix (gente da matilha nos dois
// times) não tem detecção.
// Basta um suspeito para a partida sair da conta, como a marca manual de "tinha cheater".
const (
	// CheatPreaim é o Preaim (graus) a partir do qual, para baixo, a mira é suspeita.
	CheatPreaim = 3.5
	// CheatTTD é o Time to Damage, em segundos como a API manda (reaction_time), a partir do qual,
	// para baixo, a reação é suspeita: 0.35 s são 350 ms.
	CheatTTD = 0.35
	// CheatMinRounds é o mínimo de rounds jogados (rounds_count) para Preaim e Time to Damage
	// valerem: em partida curta, ou para quem saiu cedo, poucos duelos dão números baixos sem cheat.
	CheatMinRounds = 10
	// CheatAim é a nota de Aim do perfil no Leetify (rating.aim, 0 a 100) a partir da qual, para
	// cima, a mira é suspeita. Ela não vem na partida: o refresh lê o perfil de quem é de fora
	// (store.fillAim) e guarda no board só o resultado (BoardPlayer.AimFlag). Não depende de rounds.
	CheatAim = store.CheatAim
)

// Suspect é quem a detecção automática pegou numa partida. Só vem preenchido o número que
// passou do limite; o outro fica nil.
type Suspect struct {
	ID       string
	Name     string   // o nome que veio na partida
	Preaim   *float64 // graus
	Reaction *float64 // Time to Damage, em segundos como a API manda
	// AimFlag diz que a regra de Aim do perfil pegou; Aim é a nota, enquanto o cache dela não vence.
	AimFlag bool
	Aim     *float64
}

// CheatPreaimHit diz se o Preaim está no limite de cheater. Zero ou ausente é falta de dado.
func CheatPreaimHit(v *float64) bool { return ok(v) && *v > 0 && *v <= CheatPreaim }

// CheatTTDHit diz se o Time to Damage (segundos) está no limite de cheater. Zero ou ausente é falta de dado.
func CheatTTDHit(v *float64) bool { return ok(v) && *v > 0 && *v <= CheatTTD }

// Suspects aplica a regra aos adversários da matilha na partida (store.CheatPool com members). aims
// é a nota de Aim do perfil ainda no cache (Snapshot.OppAim), só para mostrar o número.
func Suspects(b store.MatchBoard, members map[string]bool, aims map[string]store.OppAim) []Suspect {
	pool := store.CheatPool(b, func(id string) bool { return members[id] })
	var out []Suspect
	for _, p := range b.Players {
		if !pool(p) {
			continue
		}
		s := Suspect{ID: p.ID, Name: p.Name, AimFlag: p.AimFlag}
		if p.Rounds >= CheatMinRounds && CheatPreaimHit(p.Preaim) {
			s.Preaim = p.Preaim
		}
		if p.Rounds >= CheatMinRounds && CheatTTDHit(p.Reaction) {
			s.Reaction = p.Reaction
		}
		if a := aims[p.ID].Aim; s.AimFlag && ok(a) {
			s.Aim = a
		}
		if s.Preaim != nil || s.Reaction != nil || s.AimFlag {
			out = append(out, s)
		}
	}
	return out
}

// Stats diz o que pegou, no formato do site: "Preaim 3.1°", "Time to Damage 250 ms" e "Aim 98".
func (s Suspect) Stats() string {
	var parts []string
	if s.Preaim != nil {
		parts = append(parts, "Preaim "+strconv.FormatFloat(*s.Preaim, 'f', 1, 64)+"°")
	}
	if s.Reaction != nil {
		parts = append(parts, "Time to Damage "+strconv.FormatFloat(*s.Reaction*1000, 'f', 0, 64)+" ms")
	}
	if s.AimFlag {
		parts = append(parts, "Aim "+s.AimText())
	}
	return strings.Join(parts, " e ")
}

// AimText é a nota de Aim como o site mostra (inteira), ou "≥ 97" quando o número já venceu
// no cache. Vazio se a regra de Aim não pegou.
func (s Suspect) AimText() string {
	switch {
	case !s.AimFlag:
		return ""
	case s.Aim == nil:
		return "≥ " + strconv.FormatFloat(CheatAim, 'f', 0, 64)
	}
	return strconv.FormatFloat(math.Round(*s.Aim), 'f', 0, 64)
}

// Source diz de onde veio o número que não é da partida: hoje, só a nota de Aim do perfil.
func (s Suspect) Source() string {
	if !s.AimFlag {
		return ""
	}
	return "nota do perfil no Leetify"
}

// AutoText resume a detecção da partida: "Preaim 3.1° de Fulano". Vazio se não pegou ninguém.
func (mi *MatchInfo) AutoText() string {
	if mi == nil {
		return ""
	}
	parts := make([]string, 0, len(mi.Auto))
	for _, s := range mi.Auto {
		part := s.Stats() + " de " + s.Name
		if src := s.Source(); src != "" {
			part += " (" + src + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "; ")
}

// Out diz se a partida está fora da conta: marcada pela matilha ou pega pela detecção.
func (mi *MatchInfo) Out() bool { return mi != nil && (mi.Marked || len(mi.Auto) > 0) }

// Suspect diz se esse jogador foi pego pela detecção automática nessa partida.
func (mi *MatchInfo) Suspect(id string) (Suspect, bool) {
	if mi == nil {
		return Suspect{}, false
	}
	i := slices.IndexFunc(mi.Auto, func(s Suspect) bool { return s.ID == id })
	if i < 0 {
		return Suspect{}, false
	}
	return mi.Auto[i], true
}

// cheaters junta as marcas do cheaters.json com a detecção automática nas partidas completas.
type cheaters struct {
	marks map[string]store.Mark // tudo do cheaters.json, liberações inclusive
	auto  map[string][]Suspect  // detecção automática, já sem as partidas que a matilha liberou
}

func cheatersOf(s *store.Snapshot) cheaters {
	members := make(map[string]bool, len(s.Friends))
	for _, f := range s.Friends {
		members[f.Steam64ID] = true
	}
	c := cheaters{marks: s.Cheaters, auto: map[string][]Suspect{}}
	for id, b := range s.Boards {
		if mk, ok := s.Cheaters[id]; ok && mk.Cleared {
			continue
		}
		if sus := Suspects(b, members, s.OppAim); len(sus) > 0 {
			c.auto[id] = sus
		}
	}
	return c
}

// out diz se a partida sai da conta.
func (c cheaters) out(id string) bool {
	if mk, ok := c.marks[id]; ok && !mk.Cleared {
		return true
	}
	return len(c.auto[id]) > 0
}
