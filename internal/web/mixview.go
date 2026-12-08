package web

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// Lobby do mix: os lados com as vagas numeradas, o placar no meio e o veto de mapas.
// Tudo é montado aqui para o template só desenhar.

type lobbySlot struct {
	N       int
	P       *mix.Player
	SP      *stats.Player // nil para convidado
	Photo   string        // foto do Telegram de quem não tem Steam
	Captain bool
	Premier *float64
}

// Empty diz que a vaga está aberta.
func (s lobbySlot) Empty() bool { return s.P == nil }

type lobbySide struct {
	I         int // índice do time; -1 antes do sorteio
	Name      string
	Rating    float64
	Rated     bool
	Slots     []lobbySlot
	Filled    int
	Won, Lost bool
	Turn      bool
	TurnWord  string
}

type lobbyStep struct {
	Name       string
	Done, Here bool
}

type vetoMap struct {
	ID, Name, Icon string
	Order          int // 1 para o primeiro ban; 0 se não foi banido
	Team           int
	TeamName, By   string
	Proxy, Final   bool
}

type vetoView struct {
	Maps     []vetoMap
	Done     bool
	Live     bool
	Bans     int
	Total    int
	Turn     int
	TurnName string
	Captain  string
	First    string
	Last     string // time do último ban
	Final    string
}

type lobbyView struct {
	// StateWord e StateClass são o estado da etiqueta do topo, o mesmo passo da faixa.
	StateWord  string
	StateClass string
	Open       bool
	Draft      bool
	Sides      []lobbySide
	Need       int
	Steps      []lobbyStep
	Canceled   bool
	Duel       bool // dois times num jogo só: placar no meio
	Played     bool
	Scored     bool
	ScoreA     int
	ScoreB     int
	Winner     string
	Auto       bool
	Waiting    []lobbySlot
	WaitLabel  string
	Pool       []lobbySlot
	TurnName   string
	Veto       *vetoView
	MapID      string
	MapName    string
	MapIcon    string
	// Even e EvenNote explicam os times do Equilibrar times (EvenLine).
	Even     string
	EvenNote string
}

// EvenLine é a linha que explica os times equilibrados, igual no site e no grupo,
// e o aviso de quem entrou com a mediana da matilha por não ter Nota. Vazio fora do Equilibrar.
func EvenLine(m mix.Mix, v *stats.View) (line, note string) {
	if m.How != mix.HowEven || len(m.Teams) < 2 {
		return "", ""
	}
	diff := strings.Replace(strconv.FormatFloat(m.Spread(), 'f', 1, 64), ".", ",", 1)
	line = "Times equilibrados pela Nota do Grupo · diferença de " + diff
	for _, t := range m.Teams {
		for _, p := range t.Players {
			if p.Guest() || (v != nil && v.ByID[p.Steam] != nil && v.ByID[p.Steam].ScoreValue() == nil) {
				note = "Quem não tem Nota entra com a mediana da matilha."
			}
		}
	}
	return line, note
}

func (d pageData) lobbySlot(n int, p *mix.Player, captain bool) lobbySlot {
	s := lobbySlot{N: n, P: p, Captain: captain}
	if p == nil {
		return s
	}
	if p.Steam != "" && d.V != nil {
		s.SP = d.V.ByID[p.Steam]
	}
	if s.SP != nil {
		if s.SP.Profile != nil {
			s.Premier = s.SP.Profile.Ranks.Premier
		}
	} else {
		s.Photo = d.TGPhoto(p.TG)
	}
	return s
}

// lobbyOf monta a lobby do mix para a página.
func lobbyOf(m *mix.Mix, d pageData) lobbyView {
	l := lobbyView{Open: m.State == mix.StateOpen, Draft: m.State == mix.StateDraft && m.Draft != nil, Canceled: m.State == mix.StateCanceled}
	if m.Map != "" {
		l.MapID, l.MapName, l.MapIcon = m.Map, MapName(m.Map), mapIcon(m.Map)
	}
	cur := ""
	switch {
	case m.State == mix.StateOpen:
		cur = "Lista"
	case m.State == mix.StateDraft:
		cur = "Times"
	case m.Vetoing():
		cur = "Veto"
	case m.State == mix.StateClosed:
		cur = "Em jogo"
	case m.State == mix.StateDone:
		cur = "Fim"
	}
	l.StateClass, l.StateWord = m.State, mixState(m.State)
	switch cur {
	case "Times":
		l.StateClass, l.StateWord = "times", "times"
	case "Veto":
		l.StateClass, l.StateWord = "veto", "veto"
	}
	// O passo do veto só aparece quando ele rolou ou ainda pode rolar sozinho.
	names := []string{"Lista", "Times", "Veto", "Em jogo", "Fim"}
	if m.Veto == nil && (m.Map != "" || m.State == mix.StateClosed || m.State == mix.StateDone || m.State == mix.StateCanceled) {
		names = []string{"Lista", "Times", "Em jogo", "Fim"}
	}
	here := -1
	for i, n := range names {
		if n == cur {
			here = i
		}
	}
	for i, n := range names {
		l.Steps = append(l.Steps, lobbyStep{Name: n, Done: here > i || cur == "Fim", Here: i == here})
	}

	if l.Open || (l.Canceled && len(m.Teams) == 0) {
		l.Duel = true
		// Antes do sorteio, quem chega ocupa as vagas alternando os lados, como no grupo.
		if l.Open {
			l.Need = m.Need()
		}
		l.Sides = []lobbySide{{I: -1, Name: "Lado A"}, {I: -1, Name: "Lado B"}}
		for i := range 2 * m.Size {
			var p *mix.Player
			if i < len(m.Players) {
				p = &m.Players[i]
				l.Sides[i%2].Filled++
			}
			l.Sides[i%2].Slots = append(l.Sides[i%2].Slots, d.lobbySlot(i+1, p, false))
		}
		for i := 2 * m.Size; i < len(m.Players); i++ {
			l.Waiting = append(l.Waiting, d.lobbySlot(i+1, &m.Players[i], false))
		}
		if k, _ := mix.Shape(len(m.Players), m.Size); k > 2 {
			l.WaitLabel = fmt.Sprintf("Fila: com essa galera dá %d times e vira mini torneio", k)
		} else {
			l.WaitLabel = "Reserva"
		}
		return l
	}

	per := 0
	if l.Draft {
		total := len(m.Draft.Pool)
		for _, t := range m.Teams {
			total += len(t.Players)
		}
		per = (total + 1) / 2
		for i := range m.Draft.Pool {
			l.Pool = append(l.Pool, d.lobbySlot(i+1, &m.Draft.Pool[i], false))
		}
		turn := m.Draft.Turn()
		if turn < len(m.Teams) {
			l.TurnName = m.Teams[turn].Name
		}
	}
	for i := range m.Teams {
		t := &m.Teams[i]
		s := lobbySide{I: i, Name: t.Name, Rating: t.Rating(), Rated: len(t.Players) > 0}
		n := max(len(t.Players), per)
		for j := range n {
			var p *mix.Player
			if j < len(t.Players) {
				p = &t.Players[j]
				s.Filled++
			}
			s.Slots = append(s.Slots, d.lobbySlot(j+1, p, j == 0 && p != nil))
		}
		if l.Draft && m.Draft.Turn() == i {
			s.Turn, s.TurnWord = true, "escolhendo"
		}
		if m.Vetoing() && m.Veto.Turn() == i {
			s.Turn, s.TurnWord = true, "vez de banir"
		}
		l.Sides = append(l.Sides, s)
	}
	for i := range m.Bench {
		l.Waiting = append(l.Waiting, d.lobbySlot(i+1, &m.Bench[i], false))
	}
	l.WaitLabel = "Reserva"

	if len(m.Teams) == 2 && len(m.Games) == 1 {
		g := m.Games[0]
		l.Duel = true
		l.Played, l.Scored, l.Auto = g.Played(), g.Scored(), g.Auto
		l.ScoreA, l.ScoreB = g.ScoreA, g.ScoreB
		if g.Played() {
			w := 0
			if g.Winner == g.B {
				w = 1
			}
			l.Sides[w].Won, l.Sides[1-w].Lost = true, true
			l.Winner = m.Teams[g.Winner].Name
		}
	} else if len(m.Teams) == 2 && m.State == mix.StateDraft {
		l.Duel = true
	}
	l.Veto = vetoOf(m)
	l.Even, l.EvenNote = EvenLine(*m, d.V)
	return l
}

func vetoOf(m *mix.Mix) *vetoView {
	v := m.Veto
	if v == nil || len(m.Teams) < 2 {
		return nil
	}
	out := &vetoView{Done: v.Done(), Live: m.Vetoing(), Bans: len(v.Bans), Total: len(v.Pool) - 1, First: m.Teams[v.First].Name, Last: m.Teams[v.Last()].Name}
	if out.Live {
		t := v.Turn()
		out.Turn, out.TurnName, out.Captain = t, m.Teams[t].Name, m.Teams[t].Players[0].Name
	}
	if out.Done {
		out.Final = MapName(m.Map)
	}
	for _, id := range v.Pool {
		vm := vetoMap{ID: id, Name: MapName(id), Icon: mapIcon(id), Team: -1}
		if i := v.Banned(id); i >= 0 {
			b := v.Bans[i]
			vm.Order, vm.Team, vm.By, vm.Proxy = i+1, b.Team, b.By, b.Proxy
			if b.Team >= 0 && b.Team < len(m.Teams) {
				vm.TeamName = m.Teams[b.Team].Name
			}
		} else if out.Done {
			vm.Final = true
		}
		out.Maps = append(out.Maps, vm)
	}
	return out
}

// Sugerir horário pro Mix: as janelas de stats.MixTimes prontas para o template.

type timePerson struct {
	SP  *stats.Player
	Pct int
	In  bool // está na lista do mix aberto
}

type timeSlot struct {
	When    string
	Count   int
	Missing int
	InList  int
	People  []timePerson
}

type timesView struct {
	Slots []timeSlot
	// Open diz que tem mix com lista aberta agora; quem já está nela sai destacado.
	Open bool
}

// MixTimeLabel diz a janela do jeito que se fala: "hoje às 21h", "amanhã às 20h",
// "sexta (11/12) às 22h". Com now zerado a data sai sempre por extenso: o site é
// estático e fica em cache, então "hoje" ficaria errado depois da meia-noite.
func MixTimeLabel(at, now time.Time) string {
	at = at.In(brt)
	day := stats.DayNames[(int(at.Weekday())+6)%7] + at.Format(" (02/01)")
	if !now.IsZero() {
		now = now.In(brt)
		same := func(a, b time.Time) bool { return a.Format("2006-01-02") == b.Format("2006-01-02") }
		switch {
		case same(at, now):
			day = "hoje"
		case same(at, now.AddDate(0, 0, 1)):
			day = "amanhã"
		}
	}
	return fmt.Sprintf("%s às %dh", day, at.Hour())
}

// OpenMix é o mix com lista aberta valendo agora, se tiver.
func OpenMix(list []mix.Mix, now time.Time) *mix.Mix {
	for i := range list {
		if list[i].State == mix.StateOpen && list[i].Active(now) {
			return &list[i]
		}
	}
	return nil
}

func mixTimesOf(d pageData) *timesView {
	if d.V == nil {
		return nil
	}
	tv := &timesView{}
	in := map[string]bool{}
	if m := OpenMix(d.Mixes, d.Now); m != nil {
		tv.Open = true
		for _, p := range m.Players {
			if p.Steam != "" {
				in[p.Steam] = true
			}
		}
	}
	for _, s := range stats.MixTimes(d.V, d.Now) {
		ts := timeSlot{When: MixTimeLabel(s.At, time.Time{}), Count: len(s.Players), Missing: s.Missing}
		for _, l := range s.Players {
			tp := timePerson{SP: l.P, Pct: int(math.Round(l.Chance * 100)), In: in[l.P.ID]}
			if tp.In {
				ts.InList++
			}
			ts.People = append(ts.People, tp)
		}
		tv.Slots = append(tv.Slots, ts)
	}
	return tv
}
