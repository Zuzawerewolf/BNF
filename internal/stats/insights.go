package stats

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/store"
)

// Contas nossas feitas só com as partidas do /matches que sobraram em Player.Matches
// (as marcadas como "tinha cheater" já saíram). Servem aos gráficos do perfil.
// Os valores por partida são os do Leetify; aqui só se troca de unidade para casar com o perfil:
// a precisão (fração 0–1) vira 0–100 e o tempo de reação (segundos) vira ms.

// Metric é uma série por partida que o gráfico de tendência sabe desenhar.
type Metric struct {
	ID     string
	Label  string
	Group  string // "Geral", "Aim" ou "Utility"
	Unit   Unit
	Digits int
	Higher bool // maior é melhor
	Zero   bool // o zero é referência (Leetify Rating)
	Ours   bool // conta nossa, não é métrica do Leetify
	Note   string
	// Rolling é uma média móvel por si só: média, média móvel e recorte por período não se aplicam.
	Rolling bool
}

const (
	MLeetify = iota // Leetify Rating do perfil naquela partida (reconstruído por nós)
	MRating         // variação do Leetify Rating: o valor que a API traz por partida
	MKD
	MDPR
	MHead
	MAcc
	MSpray
	MReaction
	MPreaim
	MStrafe
	MUtil
	numMetrics
)

// Ours nas métricas de precisão e de reação: /v3/profile/matches as entrega em fração 0–1 e em
// segundos, e nós convertemos para % e ms para casar com o perfil. É conversão nossa, então leva a marca.
var Metrics = [numMetrics]Metric{
	MLeetify: {ID: "leetify", Label: "Leetify Rating", Group: "Geral", Unit: UnitSigned, Digits: 2, Higher: true, Zero: true, Ours: true, Rolling: true,
		Note: "O Leetify só guarda o rating atual do perfil, não o de cada partida. Aqui ele é aproximado: média das últimas 30 partidas (sem Wingman) × 100, que bate com o rating do perfil com erro médio de 0,24 ponto. Como já é uma média, não tem média do período nem média móvel. Aparece depois de 15 partidas."},
	MRating: {ID: "rating", Label: "Variação do Leetify Rating", Group: "Geral", Unit: UnitSigned, Digits: 3, Higher: true, Zero: true,
		Note: "Valor que o Leetify registra em cada partida, em escala de centésimos. A média das últimas 30 vezes 100 dá o Leetify Rating do perfil."},
	MKD:       {ID: "kd", Label: "K/D", Group: "Geral", Unit: UnitPlain, Digits: 2, Higher: true, Ours: true},
	MDPR:      {ID: "dpr", Label: "DPR", Group: "Geral", Unit: UnitPlain, Digits: 1, Higher: true},
	MHead:     {ID: "head", Label: "Head Accuracy", Group: "Aim", Unit: UnitPercent, Digits: 1, Higher: true, Ours: true},
	MAcc:      {ID: "acc", Label: "Accuracy (Enemy Spotted)", Group: "Aim", Unit: UnitPercent, Digits: 1, Higher: true, Ours: true},
	MSpray:    {ID: "spray", Label: "Spray Accuracy", Group: "Aim", Unit: UnitPercent, Digits: 1, Higher: true, Ours: true},
	MReaction: {ID: "reaction", Label: "Reaction Time", Group: "Aim", Unit: UnitMs, Digits: 0, Higher: false, Ours: true},
	MPreaim:   {ID: "preaim", Label: "Preaim", Group: "Aim", Unit: UnitDegrees, Digits: 1, Higher: false},
	MStrafe:   {ID: "strafe", Label: "Counter-Strafing", Group: "Aim", Unit: UnitPercent, Digits: 1, Higher: true, Ours: true},
	MUtil:     {ID: "util", Label: "Utility on Death", Group: "Utility", Unit: UnitPlain, Digits: 0, Higher: false},
}

// Faixas de horário, em horário de Brasília, de 4 em 4 horas.
const Bands = 6

var BandLabels = [Bands]string{"0h–4h", "4h–8h", "8h–12h", "12h–16h", "16h–20h", "20h–24h"}

var DayLabels = [7]string{"Seg", "Ter", "Qua", "Qui", "Sex", "Sáb", "Dom"}

var DayNames = [7]string{"segunda", "terça", "quarta", "quinta", "sexta", "sábado", "domingo"}

var brtZone = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*3600)
}()

// Point é uma partida na série, da mais antiga (N = 0) para a mais nova.
type Point struct {
	N       int
	M       *store.PlayerMatch
	ID      string
	At      time.Time
	Map     string
	Source  string
	Outcome string
	Mine    int
	Theirs  int
	Banned  bool
	Vals    [numMetrics]float64
	Has     [numMetrics]bool
}

// Janela do Leetify Rating reconstruído. A API só entrega o rating atual do perfil (ranks.leetify)
// e o valor de cada partida (a variação, na escala de ±0,1). Nos dados reais da matilha, a média das
// últimas 30 partidas (sem Wingman) × 100 reproduz ranks.leetify com erro médio de 0,24 ponto (19 jogadores,
// maior erro 2,1); com 20 o erro médio é 0,56 e com 50 é 0,42. Por isso o rating "da partida" é essa média
// móvel até ela, e só aparece com pelo menos LeetifyMin partidas na janela.
const (
	LeetifyWindow = 30
	LeetifyMin    = 15
)

// fillLeetify preenche MLeetify nos pontos (já em ordem de data) com a média das últimas
// LeetifyWindow partidas com rating, sem Wingman, até cada uma, vezes 100.
func fillLeetify(pts []Point) {
	var win []float64
	for i := range pts {
		p := &pts[i]
		if isWingman(p.Source) || !p.Has[MRating] {
			continue
		}
		win = append(win, p.Vals[MRating])
		if len(win) > LeetifyWindow {
			win = win[1:]
		}
		if len(win) < LeetifyMin {
			continue
		}
		sum := 0.0
		for _, v := range win {
			sum += v
		}
		p.Vals[MLeetify], p.Has[MLeetify] = sum/float64(len(win))*100, true
	}
}

// Agg soma um grupo de partidas.
type Agg struct {
	N                     int
	Wins, Losses, Ties    int
	Kills, Deaths, Assist int
	Rounds, Damage        int
	HSKills               int
	Multi                 [5]int // 1k, 2k, 3k, 4k, 5k
	Rating, DPR, KD       *float64
	// Granadas por partida, só das partidas que já trazem esses detalhes.
	Full                      int
	Flash, HE, Molotov, Smoke int
	CT, T                     *float64 // média dos ratings de lado
	ratingSum, dprSum         float64
	ratingN, dprN             int
	ctSum, tSum               float64
	ctN, tN                   int
}

// WinRate é a fração de vitórias entre as partidas, sem contar nada se o grupo é vazio.
func (a Agg) WinRate() (float64, bool) {
	if a.N == 0 {
		return 0, false
	}
	return float64(a.Wins) / float64(a.N), true
}

// PerMatch divide por partidas com detalhes (granadas).
func (a Agg) PerMatch(total int) (float64, bool) {
	if a.Full == 0 {
		return 0, false
	}
	return float64(total) / float64(a.Full), true
}

type Group struct {
	Key string
	Agg
}

type Streaks struct {
	BestWin  int
	WorstRun int // maior sequência de derrotas
}

// Banned reúne as partidas em que o Leetify avisou que havia jogador banido.
// A API só traz o booleano da partida: não diz quem foi banido nem em que time estava.
type Banned struct {
	Count   int
	Total   int
	With    Agg
	Without Agg
	List    []Point // da mais nova para a mais antiga
}

type Insights struct {
	Points  []Point
	All     Agg
	Maps    []Group
	Modes   []Group
	Heat    [7][Bands]Agg
	Days    [7]Agg
	Bands   [Bands]Agg
	Streaks Streaks
	Banned  Banned
	Have    [numMetrics]int // quantas partidas têm cada métrica
}

// BuildInsights devolve nil sem partidas.
func BuildInsights(ms []store.PlayerMatch) *Insights {
	if len(ms) == 0 {
		return nil
	}
	pts := make([]Point, len(ms))
	for i := range ms {
		pts[i] = makePoint(&ms[i])
	}
	slices.SortStableFunc(pts, func(a, b Point) int {
		return cmp.Or(a.At.Compare(b.At), strings.Compare(a.ID, b.ID))
	})
	fillLeetify(pts)
	in := &Insights{Points: pts}
	for i := range pts {
		pts[i].N = i
		for k := range numMetrics {
			if pts[i].Has[k] {
				in.Have[k]++
			}
		}
	}
	in.All = Aggregate(pts)
	in.Maps = GroupBy(pts, func(p Point) string { return p.Map })
	in.Modes = GroupBy(pts, func(p Point) string { return p.Source })

	var heat [7][Bands][]Point
	var days [7][]Point
	var bands [Bands][]Point
	var with, without []Point
	run, runKind := 0, ""
	for _, p := range pts {
		t := p.At.In(brtZone)
		d, b := (int(t.Weekday())+6)%7, t.Hour()/4
		heat[d][b] = append(heat[d][b], p)
		days[d] = append(days[d], p)
		bands[b] = append(bands[b], p)
		if p.Banned {
			with = append(with, p)
			in.Banned.List = append(in.Banned.List, p)
		} else {
			without = append(without, p)
		}
		if p.Outcome == runKind && (p.Outcome == "win" || p.Outcome == "loss") {
			run++
		} else {
			run, runKind = 1, p.Outcome
		}
		switch runKind {
		case "win":
			in.Streaks.BestWin = max(in.Streaks.BestWin, run)
		case "loss":
			in.Streaks.WorstRun = max(in.Streaks.WorstRun, run)
		}
	}
	for d := range 7 {
		in.Days[d] = Aggregate(days[d])
		for b := range Bands {
			in.Heat[d][b] = Aggregate(heat[d][b])
		}
	}
	for b := range Bands {
		in.Bands[b] = Aggregate(bands[b])
	}
	slices.Reverse(in.Banned.List)
	in.Banned.Count, in.Banned.Total = len(with), len(pts)
	in.Banned.With, in.Banned.Without = Aggregate(with), Aggregate(without)
	return in
}

func makePoint(m *store.PlayerMatch) Point {
	p := Point{M: m, ID: m.ID, At: m.FinishedAt, Map: m.Map, Source: m.DataSource, Outcome: m.Outcome,
		Mine: m.MyScore, Theirs: m.TheirScore, Banned: m.Banned}
	set := func(i int, v float64, okv bool) {
		if okv && !math.IsNaN(v) && !math.IsInf(v, 0) {
			p.Vals[i], p.Has[i] = v, true
		}
	}
	scale := func(v *float64, k float64) (float64, bool) {
		if !ok(v) {
			return 0, false
		}
		return *v * k, true
	}
	if ok(m.Rating) {
		set(MRating, *m.Rating, true)
	}
	switch {
	case m.Deaths > 0:
		set(MKD, float64(m.Kills)/float64(m.Deaths), true)
	case m.Kills > 0:
		set(MKD, float64(m.Kills), true)
	}
	if ok(m.DPR) {
		set(MDPR, *m.DPR, true)
	}
	v, o := scale(m.AccuracyHead, 100)
	set(MHead, v, o)
	v, o = scale(m.AccuracySpot, 100)
	set(MAcc, v, o)
	v, o = scale(m.SprayAccuracy, 100)
	set(MSpray, v, o)
	if v, o = scale(m.ReactionTime, 1000); o && v > 0 {
		set(MReaction, v, true)
	}
	if ok(m.Preaim) {
		set(MPreaim, *m.Preaim, true)
	}
	v, o = scale(m.CounterStrafe, 100)
	set(MStrafe, v, o)
	if ok(m.UtilityOnDeath) {
		set(MUtil, *m.UtilityOnDeath, true)
	}
	return p
}

// Aggregate soma as partidas (ordem não importa).
func Aggregate(pts []Point) Agg {
	var a Agg
	for _, p := range pts {
		m := p.M
		a.N++
		switch p.Outcome {
		case "win":
			a.Wins++
		case "loss":
			a.Losses++
		default:
			a.Ties++
		}
		a.Kills += m.Kills
		a.Deaths += m.Deaths
		a.Assist += m.Assists
		a.Rounds += m.Rounds
		a.Damage += m.Damage
		a.HSKills += m.HSKills
		a.Multi[0] += m.Multi1k
		a.Multi[1] += m.Multi2k
		a.Multi[2] += m.Multi3k
		a.Multi[3] += m.Multi4k
		a.Multi[4] += m.Multi5k
		if ok(m.Rating) {
			a.ratingSum += *m.Rating
			a.ratingN++
		}
		if ok(m.DPR) {
			a.dprSum += *m.DPR
			a.dprN++
		}
		if m.Full {
			a.Full++
			a.Flash += m.FlashThrown
			a.HE += m.HEThrown
			a.Molotov += m.MolotovThrown
			a.Smoke += m.SmokeThrown
		}
		if ok(m.CTRating) {
			a.ctSum += *m.CTRating
			a.ctN++
		}
		if ok(m.TRating) {
			a.tSum += *m.TRating
			a.tN++
		}
	}
	if a.ratingN > 0 {
		v := a.ratingSum / float64(a.ratingN)
		a.Rating = &v
	}
	if a.dprN > 0 {
		v := a.dprSum / float64(a.dprN)
		a.DPR = &v
	}
	if a.Deaths > 0 {
		v := float64(a.Kills) / float64(a.Deaths)
		a.KD = &v
	}
	if a.ctN > 0 {
		v := a.ctSum / float64(a.ctN)
		a.CT = &v
	}
	if a.tN > 0 {
		v := a.tSum / float64(a.tN)
		a.T = &v
	}
	return a
}

// GroupBy agrupa por chave, do grupo maior para o menor.
func GroupBy(pts []Point, key func(Point) string) []Group {
	by := map[string][]Point{}
	for _, p := range pts {
		k := key(p)
		by[k] = append(by[k], p)
	}
	out := make([]Group, 0, len(by))
	for k, list := range by {
		out = append(out, Group{Key: k, Agg: Aggregate(list)})
	}
	slices.SortFunc(out, func(a, b Group) int {
		return cmp.Or(cmp.Compare(b.N, a.N), strings.Compare(a.Key, b.Key))
	})
	return out
}

// Last devolve as n partidas mais novas; n <= 0 devolve todas.
func (in *Insights) Last(n int) []Point {
	if in == nil {
		return nil
	}
	if n <= 0 || n >= len(in.Points) {
		return in.Points
	}
	return in.Points[len(in.Points)-n:]
}

// MovingAvg é a média móvel de w partidas, uma por ponto. Onde a janela ainda não tem w valores
// (ou a métrica falta) fica sem valor. Janelas contam só partidas com a métrica.
func MovingAvg(pts []Point, mi, w int) (vals []float64, has []bool) {
	vals, has = make([]float64, len(pts)), make([]bool, len(pts))
	if w < 2 {
		return
	}
	var win []float64
	for i, p := range pts {
		if !p.Has[mi] {
			continue
		}
		win = append(win, p.Vals[mi])
		if len(win) > w {
			win = win[1:]
		}
		if len(win) == w {
			s := 0.0
			for _, x := range win {
				s += x
			}
			vals[i], has[i] = s/float64(w), true
		}
	}
	return
}

// SeriesStat resume uma métrica num trecho da série.
type SeriesStat struct {
	N           int
	Avg         float64
	Best, Worst *Point
	Recent      *float64 // média das últimas k partidas do trecho
	Prev        *float64 // média das k anteriores a essas
}

// Summarize calcula média, melhor e pior (segundo o sentido da métrica) e a tendência: média das últimas k
// contra a das k anteriores, quando o trecho tem pelo menos 2k partidas com a métrica.
func Summarize(pts []Point, mi, k int) SeriesStat {
	var s SeriesStat
	var vals []float64
	sum := 0.0
	for i := range pts {
		p := &pts[i]
		if !p.Has[mi] {
			continue
		}
		v := p.Vals[mi]
		vals = append(vals, v)
		sum += v
		s.N++
		if s.Best == nil || better(Metrics[mi], v, s.Best.Vals[mi]) {
			s.Best = p
		}
		if s.Worst == nil || better(Metrics[mi], s.Worst.Vals[mi], v) {
			s.Worst = p
		}
	}
	if s.N > 0 {
		s.Avg = sum / float64(s.N)
	}
	if k > 0 && len(vals) >= 2*k {
		mean := func(xs []float64) *float64 {
			t := 0.0
			for _, x := range xs {
				t += x
			}
			t /= float64(len(xs))
			return &t
		}
		s.Recent = mean(vals[len(vals)-k:])
		s.Prev = mean(vals[len(vals)-2*k : len(vals)-k])
	}
	return s
}

// better diz se a é melhor que b para a métrica.
func better(m Metric, a, b float64) bool {
	if m.Higher {
		return a > b
	}
	return a < b
}

// Better é better para fora do pacote.
func (m Metric) Better(a, b float64) bool { return better(m, a, b) }
