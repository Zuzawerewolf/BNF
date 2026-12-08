package stats

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/store"
)

// mixNow é uma segunda, 07/12/2026, meio-dia em Brasília.
var mixNow = time.Date(2026, 12, 7, 12, 0, 0, 0, brtZone)

// played é uma partida que começou às hour:10 do dia (0 = segunda) de weeksAgo semanas atrás.
// Sem rounds, então o fim é 40 min depois.
func played(weeksAgo, day, hour int) store.PlayerMatch {
	monday := time.Date(2026, 12, 7, 0, 0, 0, 0, brtZone)
	start := monday.AddDate(0, 0, day-7*weeksAgo).Add(time.Duration(hour)*time.Hour + 10*time.Minute)
	return store.PlayerMatch{FinishedAt: start.Add(40 * time.Minute).UTC()}
}

// regular joga no dia e hora dados nas semanas 1 a weeks atrás.
func regular(name string, weeks, day, hour int) *Player {
	p := &Player{ID: name, Name: name}
	for w := 1; w <= weeks; w++ {
		p.Matches = append(p.Matches, played(w, day, hour))
	}
	return p
}

func pack(ps ...*Player) *View { return &View{Players: ps} }

func TestMixTimeUsesBrasiliaAndRounds(t *testing.T) {
	// Terminou terça 01:30 UTC com 20 rounds: começou 00:50 UTC, segunda 21:50 em Brasília.
	m := store.PlayerMatch{FinishedAt: time.Date(2026, 12, 1, 1, 30, 0, 0, time.UTC), Rounds: 20}
	if w := windowOf(matchStart(m)); w != (window{0, 21}) {
		t.Fatalf("janela %+v, queria segunda 21h", w)
	}
	p := &Player{Name: "a", Matches: []store.PlayerMatch{m, played(2, 0, 21)}}
	ch := chances(p, mixNow)
	if ch[window{0, 21}] != 1 || ch[window{1, 0}] != 0 {
		t.Fatalf("chances erradas: %v", ch)
	}
}

func TestMixTimeToleranceIsOneHour(t *testing.T) {
	ch := chances(regular("a", 3, 2, 21), mixNow)
	for h, want := range map[int]float64{19: 0, 20: 1, 21: 1, 22: 1, 23: 0} {
		if got := ch[window{2, h}]; got != want {
			t.Errorf("quarta %dh: %v, queria %v", h, got, want)
		}
	}
}

func TestMixTimeThreshold(t *testing.T) {
	// Joga toda quarta às 15h; às 21h só em metade (b) ou num quarto (c) das semanas.
	b, c := regular("b", 4, 2, 15), regular("c", 4, 2, 15)
	b.Matches = append(b.Matches, played(1, 2, 21), played(2, 2, 21))
	c.Matches = append(c.Matches, played(1, 2, 21))
	s := MixTimes(pack(b, c), mixNow)
	for _, slot := range s {
		if slot.At.Hour() >= 20 && slot.At.Weekday() == time.Wednesday {
			if len(slot.Players) != 1 || slot.Players[0].P != b {
				t.Fatalf("quarta à noite devia ter só o b (50%%), veio %v", slot.Players)
			}
			return
		}
	}
	t.Fatalf("quarta à noite não apareceu: %v", s)
}

func TestMixTimeSkipsWhoHasNoHistory(t *testing.T) {
	none := &Player{Name: "sem"}
	once := regular("uma", 1, 0, 21) // uma semana só não basta
	guest := regular("convidado", 4, 0, 21)
	guest.Guest = true
	if s := MixTimes(pack(none, once, guest), mixNow); len(s) != 0 {
		t.Fatalf("ninguém devia contar: %+v", s)
	}
	if MixTimes(nil, mixNow) != nil {
		t.Fatal("sem dados, sem sugestão")
	}
}

func TestMixTimeTieGoesToEarlierAndKeepsDistance(t *testing.T) {
	// Os dois jogam segunda e quarta às 21h, igualzinho: empate entre os dias.
	a, b := regular("a", 3, 0, 21), regular("b", 3, 0, 21)
	for _, p := range []*Player{a, b} {
		for w := 1; w <= 3; w++ {
			p.Matches = append(p.Matches, played(w, 2, 21))
		}
	}
	s := MixTimes(pack(a, b), mixNow)
	if len(s) != 2 {
		t.Fatalf("queria 2 sugestões (as vizinhas saem), veio %d", len(s))
	}
	// 20h, 21h e 22h empatam (±1 h); ganha a mais cedo, e as vizinhas saem pela distância.
	if s[0].At.Weekday() != time.Monday || s[0].At.Hour() != 20 || s[1].At.Weekday() != time.Wednesday || s[1].At.Hour() != 20 {
		t.Fatalf("ordem errada: %v, %v", s[0].At, s[1].At)
	}
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if d := s[i].At.Sub(s[j].At).Abs(); d < 3*time.Hour {
				t.Fatalf("sugestões a %v uma da outra", d)
			}
		}
	}
}

func TestMixTimeSaysWhoIsMissing(t *testing.T) {
	var few, full []*Player
	for i := range 10 {
		p := regular(fmt.Sprintf("p%d", i), 2, 4, 22)
		full = append(full, p)
		if i < 3 {
			few = append(few, p)
		}
	}
	if s := MixTimes(pack(few...), mixNow); len(s) == 0 || s[0].Missing != 7 {
		t.Fatalf("com 3 prováveis faltam 7: %+v", s)
	}
	if s := MixTimes(pack(full...), mixNow); s[0].Missing != 0 || len(s[0].Players) != 10 {
		t.Fatalf("com 10 fecha: %+v", s[0])
	}
}

func TestMixTimeCurrentWeekOnlyCountsPastWindows(t *testing.T) {
	// Quarta 21h nas duas últimas semanas; nesta semana só jogou segunda de manhã.
	p := regular("a", 2, 2, 21)
	p.Matches = append(p.Matches, played(0, 0, 9))
	ch := chances(p, mixNow) // segunda meio-dia
	if got := ch[window{2, 21}]; got != 1 {
		t.Fatalf("quarta 21h desta semana ainda não chegou e não pode pesar: %v", got)
	}
	if got := ch[window{0, 9}]; math.Abs(got-1.0/3) > 1e-9 {
		t.Fatalf("segunda 9h já passou e conta as três semanas: %v", got)
	}
	for w, c := range ch {
		if c > 1 {
			t.Fatalf("chance acima de 100%% em %+v", w)
		}
	}
}
