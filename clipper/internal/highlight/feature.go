package highlight

import (
	"fmt"
	"strings"
)

// Destaques da partida, como nas transmissões de campeonato: a jogada da partida (o lance de
// maior nota) e o MVP da matilha (quem da matilha mais matou; empate vai para quem morreu
// menos e depois para quem deu mais tiro na cabeça), com o melhor lance dele e a linha de
// números que o card de MVP mostra.

// PlayerLine são os números de alguém na partida.
type PlayerLine struct {
	Steam64   string
	Kills     int
	Deaths    int
	Headshots int
	Multi     int // rounds com 3 kills ou mais
	Clutches  int // rounds ganhos sozinho contra 1 ou mais
	MVPs      int // estrelas de MVP do round
}

// String é a linha do card: "25-14 · 48% HS · 3 rounds de 3K+ · 1 clutch · 5 MVPs".
func (p PlayerLine) String() string {
	parts := []string{fmt.Sprintf("%d-%d", p.Kills, p.Deaths)}
	if p.Kills > 0 {
		parts = append(parts, fmt.Sprintf("%d%% HS", (p.Headshots*100+p.Kills/2)/p.Kills))
	}
	plural := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	if p.Multi > 0 {
		parts = append(parts, plural(p.Multi, "round de 3K+", "rounds de 3K+"))
	}
	if p.Clutches > 0 {
		parts = append(parts, plural(p.Clutches, "clutch", "clutches"))
	}
	if p.MVPs > 0 {
		parts = append(parts, plural(p.MVPs, "MVP de round", "MVPs de round"))
	}
	return strings.Join(parts, " · ")
}

// Lines conta os números de quem é da matilha.
func Lines(m Match, pack map[string]bool) map[string]*PlayerLine {
	out := map[string]*PlayerLine{}
	get := func(id string) *PlayerLine {
		if out[id] == nil {
			out[id] = &PlayerLine{Steam64: id}
		}
		return out[id]
	}
	perRound := map[[2]any]int{}
	for _, k := range m.Kills {
		if pack[k.Victim] {
			get(k.Victim).Deaths++
		}
		if k.Teamkill || k.Killer == "" || k.Killer == k.Victim || !pack[k.Killer] {
			continue
		}
		p := get(k.Killer)
		p.Kills++
		if k.Headshot {
			p.Headshots++
		}
		perRound[[2]any{k.Killer, k.Round}]++
	}
	for key, n := range perRound {
		if n >= 3 {
			get(key[0].(string)).Multi++
		}
	}
	for _, r := range m.Rounds {
		if pack[r.ClutchBy] && r.ClutchVs >= 1 {
			get(r.ClutchBy).Clutches++
		}
		if pack[r.MVP] {
			get(r.MVP).MVPs++
		}
	}
	return out
}

// Features acha nos lances a jogada da partida e o melhor lance do MVP da matilha (índices em
// moments, -1 se não tem) e devolve a linha do MVP. O MVP sem lance nenhum fica sem clipe.
func Features(m Match, pack map[string]bool, moments []Moment) (play, mvp int, mvpLine PlayerLine) {
	play, mvp = -1, -1
	for i, mo := range moments {
		if play < 0 || mo.Score > moments[play].Score {
			play = i
		}
	}
	var best *PlayerLine
	for _, p := range Lines(m, pack) {
		if p.Kills == 0 {
			continue
		}
		if best == nil || p.Kills > best.Kills ||
			(p.Kills == best.Kills && (p.Deaths < best.Deaths ||
				(p.Deaths == best.Deaths && (p.Headshots > best.Headshots ||
					(p.Headshots == best.Headshots && p.Steam64 < best.Steam64))))) {
			best = p
		}
	}
	if best == nil {
		return play, -1, PlayerLine{}
	}
	for i, mo := range moments {
		if mo.Steam64 == best.Steam64 && (mvp < 0 || mo.Score > moments[mvp].Score) {
			mvp = i
		}
	}
	return play, mvp, *best
}
