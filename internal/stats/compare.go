package stats

import (
	"math"
	"slices"
)

// Comparação com a média da matilha, a dos rótulos "melhor que a média" e "pior que a
// média" do perfil. A Nota do Grupo usa a mesma conta no bônus (BetterBonus por linha
// "up"), então a tela e a nota contam exatamente as mesmas coisas.
//
// A média é de quem tem o dado, com o próprio jogador junto. Nenhuma linha usa a Nota do
// Grupo, então o bônus não depende de si mesmo.

// BetterMargin é a diferença mínima para a média, em fração da média, para marcar a linha.
const BetterMargin = 0.05

// CompareLine é um número do perfil comparado com a média da matilha.
type CompareLine struct {
	Label  string
	Unit   Unit
	Digits int
	// Higher diz que maior é melhor.
	Higher bool
	// Recent põe a linha no bloco "Nas partidas recentes" (conta nossa); sem ele, a linha
	// fica em "Números do Leetify".
	Recent bool
	Get    func(*Player) *float64
}

// CompareLines são as linhas comparadas, na ordem em que o perfil mostra.
var CompareLines = []CompareLine{
	{Label: "Head Accuracy", Unit: UnitPercent, Digits: 1, Higher: true, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.AccuracyHead })},
	{Label: "Reaction Time", Unit: UnitMs, Digits: 0, Higher: false, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.ReactionTimeMs })},
	{Label: "Preaim", Unit: UnitDegrees, Digits: 1, Higher: false, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.Preaim })},
	{Label: "Spray Accuracy", Unit: UnitPercent, Digits: 1, Higher: true, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.SprayAccuracy })},
	{Label: "Counter-Strafing", Unit: UnitPercent, Digits: 1, Higher: true, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.CounterStrafingGoodShotsRatio })},
	{Label: "Trade Kill Success", Unit: UnitPercent, Digits: 1, Higher: true, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.TradeKillsSuccessPercentage })},
	{Label: "Flashbangs Thrown", Unit: UnitPlain, Digits: 2, Higher: true, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.FlashbangThrown })},
	{Label: "Enemies Flashed per Flashbang", Unit: UnitPlain, Digits: 2, Higher: true, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.FlashbangHitFoePerFlashbang })},
	{Label: "Teammates Flashed per Flashbang", Unit: UnitPlain, Digits: 2, Higher: false, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.FlashbangHitFriendPerFlashbang })},
	{Label: "Flashbangs Leading to Kill", Unit: UnitPlain, Digits: 2, Higher: true, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.FlashbangLeadingToKill })},
	{Label: "HE Damage", Unit: UnitPlain, Digits: 1, Higher: true, Get: prof(func(x *Player) *float64 { return x.Profile.Stats.HEFoesDamageAvg })},
	{Label: "Winrate", Unit: UnitFraction, Digits: 1, Higher: true, Get: prof(func(x *Player) *float64 { return x.Profile.Winrate })},
	{Label: "K/D", Unit: UnitPlain, Digits: 2, Higher: true, Recent: true, Get: func(x *Player) *float64 { return x.KD }},
}

// Compared é uma linha de CompareLines para um jogador.
type Compared struct {
	Line  CompareLine
	Value *float64
	Avg   *float64
	Cmp   string // "up" (melhor que a média), "down" (pior) ou ""
}

// Average é a média do número entre os jogadores que têm o dado; nil se ninguém tem.
// Os valores são somados em ordem crescente, então a ordem da lista não muda o resultado
// (a nota e a página recebem a matilha em ordens diferentes).
func Average(players []*Player, get func(*Player) *float64) *float64 {
	vals := make([]float64, 0, len(players))
	for _, p := range players {
		if p == nil {
			continue
		}
		if v := get(p); ok(v) {
			vals = append(vals, *v)
		}
	}
	if len(vals) == 0 {
		return nil
	}
	slices.Sort(vals)
	sum := 0.0
	for _, v := range vals {
		sum += v
	}
	a := sum / float64(len(vals))
	if !ok(&a) {
		return nil
	}
	return &a
}

// Compare diz se v está acima ("up") ou abaixo ("down") da média, já considerando se
// maior é melhor. Diferença menor que BetterMargin da média, média zero ou dado
// faltando dão "".
func Compare(v, avg *float64, higherBetter bool) string {
	if !ok(v) || !ok(avg) || *avg == 0 {
		return ""
	}
	diff := (*v - *avg) / math.Abs(*avg)
	if math.IsNaN(diff) || math.Abs(diff) < BetterMargin {
		return ""
	}
	if (diff > 0) == higherBetter {
		return "up"
	}
	return "down"
}

// PackAverages é a média da matilha em cada linha de CompareLines, na mesma ordem.
func PackAverages(pack []*Player) []*float64 {
	out := make([]*float64, len(CompareLines))
	for i, l := range CompareLines {
		out[i] = Average(pack, l.Get)
	}
	return out
}

// CompareWith compara o jogador com médias já calculadas por PackAverages.
func CompareWith(p *Player, avgs []*float64) []Compared {
	out := make([]Compared, len(CompareLines))
	for i, l := range CompareLines {
		c := Compared{Line: l}
		if p != nil {
			c.Value = l.Get(p)
		}
		if i < len(avgs) {
			c.Avg = avgs[i]
		}
		c.Cmp = Compare(c.Value, c.Avg, l.Higher)
		out[i] = c
	}
	return out
}

// CompareToPack compara o jogador com a média da matilha em cada linha de CompareLines.
func CompareToPack(p *Player, pack []*Player) []Compared {
	return CompareWith(p, PackAverages(pack))
}

// CountBetter conta as linhas "melhor que a média". Cada uma vale BetterBonus na nota.
func CountBetter(cs []Compared) int {
	n := 0
	for _, c := range cs {
		if c.Cmp == "up" {
			n++
		}
	}
	return n
}
