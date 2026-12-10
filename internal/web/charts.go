package web

import (
	"fmt"
	"html/template"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// Gráficos do perfil. Todo SVG sai pronto do servidor e funciona sem script; o charts.js só
// acrescenta tooltip, troca de métrica e de período. Todo texto que vem de dado (mapa, nome,
// apelido) passa por esc antes de entrar no SVG.
//
// As medidas do gráfico de tendência (tw, th, margens) são as mesmas do charts.js.

const (
	tw, th               = 720.0, 260.0
	tml, tmr, tmt, tmb   = 54.0, 14.0, 14.0, 30.0
	denseAfter           = 40
	barW, barRow         = 360.0, 30.0
	barLabelW, barX0     = 112.0, 118.0
	barX1                = 292.0
	maxMapBars, maxMates = 8, 8
	trendMA              = 5
	bannedListShown      = 10
)

func esc(s string) string { return template.HTMLEscapeString(s) }

// cf formata coordenada sem deixar NaN ou Inf chegarem ao SVG.
func cf(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func shortDT(t time.Time) string { return t.In(brt).Format("02/01 15:04") }
func shortD(t time.Time) string  { return t.In(brt).Format("02/01") }
func fullD(t time.Time) string   { return t.In(brt).Format("02/01/2006") }

func ordinal(rank, of int) string { return fmt.Sprintf("%dº de %d", rank, of) }

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// fmtDiff mostra a diferença na unidade da métrica: pontos percentuais, ms, graus.
func fmtDiff(d float64, u stats.Unit, digits int) string {
	s := fixed(d, digits)
	if s == "0" || s == "-0" {
		return "0"
	}
	if d > 0 {
		s = "+" + s
	}
	switch u {
	case stats.UnitPercent:
		return s + " pp"
	case stats.UnitMs:
		return s + " ms"
	case stats.UnitDegrees:
		return s + "°"
	}
	return s
}

func niceStep(span float64, target int) float64 {
	raw := span / float64(target)
	if !(raw > 0) || math.IsInf(raw, 0) {
		return 1
	}
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	switch n := raw / mag; {
	case n <= 1:
		return mag
	case n <= 2:
		return 2 * mag
	case n <= 2.5:
		return 2.5 * mag
	case n <= 5:
		return 5 * mag
	}
	return 10 * mag
}

func niceTicks(lo, hi float64) []float64 {
	step := niceStep(hi-lo, 5)
	first := math.Ceil(lo/step - 1e-9)
	var out []float64
	for i := 0; i < 12; i++ {
		t := (first + float64(i)) * step
		if t > hi+step*1e-9 {
			break
		}
		out = append(out, t)
	}
	return out
}

// ---------- estruturas que o template usa ----------

type ixTile struct {
	Label  string
	Value  template.HTML
	Avg    string
	Diff   string
	Rank   string
	Cls    string // up (melhor que a média), down (pior) ou vazio
	Bullet template.HTML
	Ours   bool
	Hint   string
}

type ixTab struct {
	ID, Label string
	On        bool
	HTML      template.HTML
}

type ixTabs struct {
	ID    string
	Label string // nome do grupo de botões, lido por leitor de tela
	Tabs  []ixTab
}

type ixKV struct{ K, V, Sub, Cls string }

type ixSum struct {
	N     int
	On    bool
	Items []ixKV
}

type ixTrendMetric struct {
	ID, Label, Group string
	Ours, On         bool
	Svg              template.HTML
	Note             string
	Rolling          bool
	Sums             []ixSum
}

type ixPeriod struct {
	N     int
	Label string
	On    bool
}

type ixTrend struct {
	Metrics []ixTrendMetric
	Periods []ixPeriod
	Banned  bool
}

type ixRank struct {
	Label string
	Value template.HTML
	Sub   string
	Rank  string
	Icon  string
}

type ixBanMatch struct {
	Date, Map, Source, Score, Outcome, Rating, KD string
}

type ixCmp struct {
	Label, With, Without string
	Better               string // "with", "without" ou ""
}

type ixProfileBan struct{ Platform, Nick, Since string }

type ixBanned struct {
	Count, Total int
	Pct          string
	Few          bool
	Cmp          []ixCmp
	Timeline     template.HTML
	List, More   []ixBanMatch
	Bans         []ixProfileBan
}

type ixData struct {
	Matches  int
	Trend    *ixTrend
	Rating   []ixTile
	CT       template.HTML
	CTOurs   template.HTML
	Aim      []ixTile
	Util     []ixTile
	Nades    template.HTML
	Open     template.HTML
	Trades   []ixTile
	Ranks    []ixRank
	Multi    *ixTabs
	Maps     *ixTabs
	Modes    *ixTabs
	Heat     *ixTabs
	Mates    *ixTabs
	Seq      template.HTML
	BestWin  int
	WorstRun int
	Banned   *ixBanned
}

// ---------- matilha ----------

type squadInfo struct {
	Avg, Min, Max float64
	N             int
}

func squadOf(all []*stats.Player, get func(*stats.Player) *float64) squadInfo {
	var s squadInfo
	sum := 0.0
	for _, p := range all {
		v := get(p)
		if !valid(v) {
			continue
		}
		if s.N == 0 || *v < s.Min {
			s.Min = *v
		}
		if s.N == 0 || *v > s.Max {
			s.Max = *v
		}
		sum += *v
		s.N++
	}
	if s.N > 0 {
		s.Avg = sum / float64(s.N)
	}
	return s
}

// rankOf é a posição de p entre quem da matilha tem o dado (empates dividem a posição).
// Devolve 0, 0 para quem está fora da matilha.
func rankOf(all []*stats.Player, p *stats.Player, get func(*stats.Player) *float64, higher bool) (int, int) {
	mine := get(p)
	if !valid(mine) || !slices.Contains(all, p) {
		return 0, 0
	}
	rank, of := 1, 0
	for _, q := range all {
		v := get(q)
		if !valid(v) {
			continue
		}
		of++
		if (higher && *v > *mine) || (!higher && *v < *mine) {
			rank++
		}
	}
	return rank, of
}

type statDef struct {
	Label  string
	Get    func(*stats.Player) *float64
	Unit   stats.Unit
	Digits int
	Higher bool
	Suffix string
	Fixed  *[2]float64 // régua fixa do bullet; sem ela, a régua segue a matilha
	Sym    bool        // régua simétrica em torno de zero
	Hint   string
}

func prof(f func(*leetify.Profile) *float64) func(*stats.Player) *float64 {
	return func(p *stats.Player) *float64 {
		if p.Profile == nil {
			return nil
		}
		return f(p.Profile)
	}
}

var scale100 = &[2]float64{0, 100}

var ratingDefs = []statDef{
	{Label: "Aim", Get: prof(func(p *leetify.Profile) *float64 { return p.Rating.Aim }), Unit: stats.UnitInt, Higher: true, Fixed: scale100},
	{Label: "Positioning", Get: prof(func(p *leetify.Profile) *float64 { return p.Rating.Positioning }), Unit: stats.UnitInt, Higher: true, Fixed: scale100},
	{Label: "Utility", Get: prof(func(p *leetify.Profile) *float64 { return p.Rating.Utility }), Unit: stats.UnitInt, Higher: true, Fixed: scale100},
	{Label: "Clutch", Get: prof(func(p *leetify.Profile) *float64 { return p.Rating.Clutch }), Unit: stats.UnitSigned, Digits: 4, Higher: true, Sym: true, Hint: "escala própria, em torno de zero"},
	{Label: "Opening", Get: prof(func(p *leetify.Profile) *float64 { return p.Rating.Opening }), Unit: stats.UnitSigned, Digits: 4, Higher: true, Sym: true, Hint: "escala própria, em torno de zero"},
}

var aimDefs = []statDef{
	{Label: "Accuracy (Enemy Spotted)", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.AccuracyEnemySpotted }), Unit: stats.UnitPercent, Digits: 1, Higher: true},
	{Label: "Head Accuracy", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.AccuracyHead }), Unit: stats.UnitPercent, Digits: 1, Higher: true},
	{Label: "Spray Accuracy", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.SprayAccuracy }), Unit: stats.UnitPercent, Digits: 1, Higher: true},
	{Label: "Counter-Strafing", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.CounterStrafingGoodShotsRatio }), Unit: stats.UnitPercent, Digits: 1, Higher: true},
	{Label: "Preaim", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.Preaim }), Unit: stats.UnitDegrees, Digits: 1, Higher: false, Hint: "menor é melhor"},
	{Label: "Reaction Time", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.ReactionTimeMs }), Unit: stats.UnitMs, Higher: false, Hint: "menor é melhor"},
}

var utilDefs = []statDef{
	{Label: "Flashbangs Thrown", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.FlashbangThrown }), Unit: stats.UnitPlain, Digits: 2, Higher: true},
	{Label: "Enemies Flashed per Flashbang", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.FlashbangHitFoePerFlashbang }), Unit: stats.UnitPlain, Digits: 2, Higher: true},
	{Label: "Teammates Flashed per Flashbang", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.FlashbangHitFriendPerFlashbang }), Unit: stats.UnitPlain, Digits: 2, Higher: false, Hint: "menor é melhor"},
	{Label: "Flashbangs Leading to Kill", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.FlashbangLeadingToKill }), Unit: stats.UnitPlain, Digits: 2, Higher: true},
	{Label: "Enemy Flash Duration", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.FlashbangHitFoeAvgDuration }), Unit: stats.UnitPlain, Digits: 2, Higher: true, Suffix: " s"},
	{Label: "HE Damage", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.HEFoesDamageAvg }), Unit: stats.UnitPlain, Digits: 1, Higher: true},
	{Label: "HE Friends Damage", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.HEFriendsDamageAvg }), Unit: stats.UnitPlain, Digits: 1, Higher: false, Hint: "menor é melhor"},
	{Label: "Utility on Death", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.UtilityOnDeathAvg }), Unit: stats.UnitPlain, Digits: 1, Higher: false, Hint: "menor é melhor"},
}

var tradeDefs = []statDef{
	{Label: "Trade Kill Success", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.TradeKillsSuccessPercentage }), Unit: stats.UnitPercent, Digits: 1, Higher: true},
	{Label: "Traded Deaths Success", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.TradedDeathsSuccessPercentage }), Unit: stats.UnitPercent, Digits: 1, Higher: true},
	{Label: "Trade Kill Opportunities per Round", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.TradeKillOpportunitiesPerRound }), Unit: stats.UnitPlain, Digits: 2, Higher: true},
}

var openDefs = []statDef{
	{Label: "CT Opening Duel Success", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.CTOpeningDuelSuccessPercentage }), Unit: stats.UnitPercent, Digits: 1, Higher: true},
	{Label: "T Opening Duel Success", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.TOpeningDuelSuccessPercentage }), Unit: stats.UnitPercent, Digits: 1, Higher: true},
	{Label: "CT Opening Aggression Success", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.CTOpeningAggressionSuccessRate }), Unit: stats.UnitPercent, Digits: 1, Higher: true},
	{Label: "T Opening Aggression Success", Get: prof(func(p *leetify.Profile) *float64 { return p.Stats.TOpeningAggressionSuccessRate }), Unit: stats.UnitPercent, Digits: 1, Higher: true},
}

func valText(v float64, d statDef) string {
	return FormatValue(v, d.Unit, d.Digits) + d.Suffix
}

// tile monta um número do perfil: o valor do Leetify como veio, a média da matilha (separada e rotulada),
// a diferença e a posição. Sem dado do jogador, devolve ok = false.
func tile(all []*stats.Player, p *stats.Player, d statDef) (ixTile, bool) {
	mine := d.Get(p)
	if !valid(mine) {
		return ixTile{}, false
	}
	t := ixTile{Label: d.Label, Hint: d.Hint, Value: template.HTML(esc(valText(*mine, d)))}
	sq := squadOf(all, d.Get)
	if sq.N > 0 {
		t.Avg = valText(sq.Avg, d)
		diff := *mine - sq.Avg
		t.Diff = fmtDiff(diff, d.Unit, d.Digits)
		if t.Diff == "0" {
			t.Diff = ""
		}
		if rel := math.Abs(diff); rel > 0 && (sq.Avg == 0 || rel/math.Abs(sq.Avg) >= 0.05) {
			if (diff > 0) == d.Higher {
				t.Cls = "up"
			} else {
				t.Cls = "down"
			}
		}
	}
	if r, of := rankOf(all, p, d.Get, d.Higher); r > 0 && of > 1 {
		t.Rank = ordinal(r, of)
	}
	t.Bullet = bullet(d, *mine, sq, t)
	return t, true
}

func tiles(all []*stats.Player, p *stats.Player, defs []statDef) []ixTile {
	var out []ixTile
	for _, d := range defs {
		if t, ok := tile(all, p, d); ok {
			out = append(out, t)
		}
	}
	return out
}

// bullet mostra onde o jogador está na régua e onde fica a média da matilha (traço).
func bullet(d statDef, v float64, sq squadInfo, t ixTile) template.HTML {
	lo, hi := v, v
	if sq.N > 0 {
		lo, hi = math.Min(lo, sq.Min), math.Max(hi, sq.Max)
	}
	switch {
	case d.Fixed != nil:
		lo, hi = d.Fixed[0], d.Fixed[1]
	case d.Sym:
		m := math.Max(math.Max(math.Abs(lo), math.Abs(hi)), 1e-6) * 1.25
		lo, hi = -m, m
	default:
		pad := math.Max((hi-lo)*0.15, math.Max(math.Abs(hi), 1e-3)*0.02)
		lo, hi = lo-pad, hi+pad
	}
	pos := func(x float64) float64 { return 6 + clamp((x-lo)/(hi-lo), 0, 1)*188 }
	var b strings.Builder
	tip := d.Label + " · " + valText(v, d)
	if t.Avg != "" {
		tip += " · média da matilha " + t.Avg
	}
	if t.Diff != "" {
		tip += " · " + t.Diff
	}
	if t.Rank != "" {
		tip += " · " + t.Rank
	}
	fmt.Fprintf(&b, `<svg class="ix-bullet ix-plot" viewBox="0 0 200 18" role="group" aria-label="%s"><g class="ix-tip" role="img" aria-label="%s" tabindex="0"><rect class="ix-hit" x="0" y="0" width="200" height="18"/><rect class="ix-track" x="6" y="7" width="188" height="4" rx="2"/>`, esc(d.Label), esc(tip))
	if (d.Sym || (lo < 0 && hi > 0)) && d.Fixed == nil {
		fmt.Fprintf(&b, `<line class="ix-zero" x1="%s" x2="%s" y1="3" y2="15"/>`, cf(pos(0)), cf(pos(0)))
	}
	if sq.N > 0 {
		fmt.Fprintf(&b, `<line class="ix-avgmark" x1="%s" x2="%s" y1="2" y2="16"/>`, cf(pos(sq.Avg)), cf(pos(sq.Avg)))
	}
	fmt.Fprintf(&b, `<circle class="ix-me" cx="%s" cy="9" r="5"/></g></svg>`, cf(pos(v)))
	return template.HTML(b.String())
}

// ---------- barras horizontais ----------

type ixBar struct {
	Label string
	Icon  string
	Val   float64
	Has   bool
	Text  string
	Tip   string
	Cls   string
	Mark  *float64
}

type ixBarOpt struct {
	Min, Max *float64
	Ref      *float64
}

func hbars(label string, items []ixBar, o ixBarOpt) template.HTML {
	if len(items) == 0 {
		return ""
	}
	lo, hi := 0.0, 0.0
	for _, it := range items {
		if it.Has {
			lo, hi = math.Min(lo, it.Val), math.Max(hi, it.Val)
		}
		if it.Mark != nil && valid(it.Mark) {
			lo, hi = math.Min(lo, *it.Mark), math.Max(hi, *it.Mark)
		}
	}
	if o.Min != nil {
		lo = *o.Min
	}
	if o.Max != nil {
		hi = *o.Max
	}
	if hi-lo < 1e-9 {
		hi = lo + 1
	}
	bw := barX1 - barX0
	x := func(v float64) float64 { return barX0 + clamp((v-lo)/(hi-lo), 0, 1)*bw }
	zero := x(0)
	h := float64(len(items))*barRow + 6
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="ix-bars ix-plot" viewBox="0 0 %s %s" role="group" aria-label="%s">`, cf(barW), cf(h), esc(label))
	if o.Ref != nil {
		fmt.Fprintf(&b, `<line class="ix-ref" x1="%s" x2="%s" y1="2" y2="%s"/>`, cf(x(*o.Ref)), cf(x(*o.Ref)), cf(h-2))
	}
	for i, it := range items {
		y := 3 + float64(i)*barRow
		tabindex := ""
		if i == 0 {
			tabindex = ` tabindex="0"`
		}
		fmt.Fprintf(&b, `<g class="ix-tip ix-row" role="img" aria-label="%s"%s><rect class="ix-hit" x="0" y="%s" width="%s" height="%s"/>`, esc(it.Tip), tabindex, cf(y), cf(barW), cf(barRow))
		lx := 2.0
		if it.Icon != "" {
			fmt.Fprintf(&b, `<image href="%s" x="2" y="%s" width="20" height="20"/>`, esc(it.Icon), cf(y+5))
			lx = 28
		}
		fmt.Fprintf(&b, `<text class="ix-lbl" x="%s" y="%s">%s</text>`, cf(lx), cf(y+19), esc(trunc(it.Label, 13)))
		fmt.Fprintf(&b, `<rect class="ix-track" x="%s" y="%s" width="%s" height="10" rx="5"/>`, cf(barX0), cf(y+10), cf(bw))
		if it.Has {
			x0, x1 := math.Min(zero, x(it.Val)), math.Max(zero, x(it.Val))
			w := x1 - x0
			if it.Val != 0 && w < 2 {
				w = 2
			}
			fmt.Fprintf(&b, `<rect class="ix-bar %s" x="%s" y="%s" width="%s" height="10" rx="3"/>`, esc(it.Cls), cf(x0), cf(y+10), cf(w))
		}
		if it.Mark != nil && valid(it.Mark) {
			fmt.Fprintf(&b, `<line class="ix-avgmark" x1="%s" x2="%s" y1="%s" y2="%s"/>`, cf(x(*it.Mark)), cf(x(*it.Mark)), cf(y+6), cf(y+24))
		}
		fmt.Fprintf(&b, `<text class="ix-val" x="%s" y="%s" text-anchor="end">%s</text></g>`, cf(barW-2), cf(y+19), esc(it.Text))
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

// ---------- tendência por partida ----------

func outcomeText(p stats.Point) string {
	return fmt.Sprintf("%s %d–%d", OutcomeLabel(p.Outcome), p.Mine, p.Theirs)
}

func pointTip(p stats.Point, m stats.Metric) string {
	s := fmt.Sprintf("%s · %s · %s · %s %s", MapName(p.Map), shortDT(p.At), outcomeText(p), m.Label, FormatValue(p.Vals[indexOf(m.ID)], m.Unit, m.Digits))
	if p.Banned {
		s += " · tinha jogador banido"
	}
	return s
}

func indexOf(id string) int {
	for i, m := range stats.Metrics {
		if m.ID == id {
			return i
		}
	}
	return 0
}

func unitName(u stats.Unit) string {
	switch u {
	case stats.UnitSigned:
		return "signed"
	case stats.UnitPercent:
		return "percent"
	case stats.UnitMs:
		return "ms"
	case stats.UnitDegrees:
		return "deg"
	}
	return "plain"
}

func trendSVG(pts []stats.Point, mi int) template.HTML {
	m := stats.Metrics[mi]
	n := len(pts)
	type vp struct {
		i int
		p stats.Point
	}
	var vs []vp
	lo, hi := math.Inf(1), math.Inf(-1)
	for i, p := range pts {
		if p.Has[mi] {
			vs = append(vs, vp{i, p})
			lo, hi = math.Min(lo, p.Vals[mi]), math.Max(hi, p.Vals[mi])
		}
	}
	if len(vs) == 0 {
		return ""
	}
	if m.Zero {
		lo, hi = math.Min(lo, 0), math.Max(hi, 0)
	}
	if hi-lo < 1e-9 {
		d := math.Max(math.Abs(hi)*0.05, 0.5*math.Pow(10, -float64(m.Digits)))
		lo, hi = lo-d, hi+d
	}
	pad := (hi - lo) * 0.08
	lo, hi = lo-pad, hi+pad
	pw, ph := tw-tml-tmr, th-tmt-tmb
	px := func(i int) float64 {
		if n <= 1 {
			return tml + pw/2
		}
		return tml + float64(i)/float64(n-1)*pw
	}
	py := func(v float64) float64 { return tmt + (hi-v)/(hi-lo)*ph }

	ma, maHas := stats.MovingAvg(pts, mi, trendMA)
	if m.Rolling {
		maHas = make([]bool, len(pts)) // já é uma média: sem média móvel por cima
	}
	sum := 0.0
	for _, v := range vs {
		sum += v.p.Vals[mi]
	}
	avg := sum / float64(len(vs))
	ext := stats.Summarize(pts, mi, 0)
	best, worst := ext.Best, ext.Worst

	var b strings.Builder
	rad := 3.5
	if len(vs) > denseAfter {
		rad = 2.6
	}
	higher := "0"
	if m.Higher {
		higher = "1"
	}
	zero := "0"
	if m.Zero {
		zero = "1"
	}
	rollAttr := ""
	if m.Rolling {
		rollAttr = " data-rolling"
	}
	fmt.Fprintf(&b, `<svg class="ix-svg ix-trend-svg ix-plot" viewBox="0 0 %s %s" role="group" aria-label="%s por partida, da mais antiga para a mais nova, %d partidas" data-n="%d" data-unit="%s" data-digits="%d" data-zero="%s" data-higher="%s"%s>`,
		cf(tw), cf(th), esc(m.Label), len(vs), n, unitName(m.Unit), m.Digits, zero, higher, rollAttr)
	b.WriteString(`<g class="ix-gl">`)
	for _, t := range niceTicks(lo, hi) {
		fmt.Fprintf(&b, `<line x1="%s" x2="%s" y1="%s" y2="%s"/><text x="%s" y="%s" text-anchor="end">%s</text>`,
			cf(tml), cf(tw-tmr), cf(py(t)), cf(py(t)), cf(tml-8), cf(py(t)+4), esc(FormatValue(t, m.Unit, m.Digits)))
	}
	b.WriteString(`</g><g class="ix-xt">`)
	xs := []int{0}
	if mid := (n - 1) / 2; mid > 0 && mid < n-1 {
		xs = append(xs, mid)
	}
	if n > 1 {
		xs = append(xs, n-1)
	}
	for k, i := range xs {
		anchor := "middle"
		if k == 0 {
			anchor = "start"
		} else if k == len(xs)-1 {
			anchor = "end"
		}
		fmt.Fprintf(&b, `<text x="%s" y="%s" text-anchor="%s">%s</text>`, cf(px(i)), cf(th-8), anchor, esc(shortD(pts[i].At)))
	}
	b.WriteString(`</g>`)
	zcls := "ix-zero"
	if !(lo < 0 && hi > 0) {
		zcls += " off"
	}
	fmt.Fprintf(&b, `<line class="%s" x1="%s" x2="%s" y1="%s" y2="%s"/>`, zcls, cf(tml), cf(tw-tmr), cf(py(0)), cf(py(0)))
	avgCls := "ix-avg"
	if m.Rolling {
		avgCls += " off"
	}
	fmt.Fprintf(&b, `<line class="%s" x1="%s" x2="%s" y1="%s" y2="%s"/>`, avgCls, cf(tml), cf(tw-tmr), cf(py(avg)), cf(py(avg)))
	var line, maLine strings.Builder
	for _, v := range vs {
		fmt.Fprintf(&line, "%s,%s ", cf(px(v.i)), cf(py(v.p.Vals[mi])))
		if maHas[v.i] {
			fmt.Fprintf(&maLine, "%s,%s ", cf(px(v.i)), cf(py(ma[v.i])))
		}
	}
	fmt.Fprintf(&b, `<polyline class="ix-ma" points="%s"/><polyline class="ix-line" points="%s"/><g class="ix-pts">`, strings.TrimSpace(maLine.String()), strings.TrimSpace(line.String()))
	for k, v := range vs {
		cls := "ix-pt ix-tip " + map[string]string{"win": "w", "loss": "l"}[v.p.Outcome]
		if v.p.Banned {
			cls += " b"
		}
		if best != nil && best.N == v.p.N {
			cls += " best"
		}
		if worst != nil && worst.N == v.p.N {
			cls += " worst"
		}
		attrs := ""
		if k == len(vs)-1 {
			attrs = ` tabindex="0"`
		}
		maAttr := ""
		if maHas[v.i] {
			maAttr = fmt.Sprintf(` data-ma="%s"`, strconv.FormatFloat(ma[v.i], 'f', 4, 64))
		}
		fmt.Fprintf(&b, `<circle class="%s" cx="%s" cy="%s" r="%s" data-i="%d" data-v="%s" data-d="%s"%s role="img" aria-label="%s"%s/>`,
			cls, cf(px(v.i)), cf(py(v.p.Vals[mi])), cf(rad), v.i, strconv.FormatFloat(v.p.Vals[mi], 'f', 4, 64), esc(shortD(v.p.At)), maAttr, esc(pointTip(v.p, m)), attrs)
	}
	fmt.Fprintf(&b, `</g><line class="ix-cross" x1="0" x2="0" y1="%s" y2="%s"/><rect class="ix-hit" x="%s" y="%s" width="%s" height="%s"/></svg>`,
		cf(tmt), cf(th-tmb), cf(tml), cf(tmt), cf(pw), cf(ph))
	return template.HTML(b.String())
}

func trendSums(pts []stats.Point, mi int, n int) ixSum {
	m := stats.Metrics[mi]
	seg := pts
	if n > 0 && n < len(pts) {
		seg = pts[len(pts)-n:]
	}
	s := stats.Summarize(seg, mi, 5)
	sum := ixSum{N: n}
	if s.N == 0 {
		return sum
	}
	where := func(p *stats.Point) string { return MapName(p.Map) + " · " + shortD(p.At) }
	if m.Rolling {
		// Média de uma média não diz nada: mostra onde o rating terminou, os extremos e quanto andou.
		var first, last *stats.Point
		for i := range seg {
			if seg[i].Has[mi] {
				if first == nil {
					first = &seg[i]
				}
				last = &seg[i]
			}
		}
		sum.Items = append(sum.Items, ixKV{K: "Atual", V: FormatValue(last.Vals[mi], m.Unit, m.Digits), Sub: where(last)})
		if s.Best != nil {
			sum.Items = append(sum.Items, ixKV{K: "Melhor", V: FormatValue(s.Best.Vals[mi], m.Unit, m.Digits), Sub: where(s.Best), Cls: "up"})
		}
		if s.Worst != nil {
			sum.Items = append(sum.Items, ixKV{K: "Pior", V: FormatValue(s.Worst.Vals[mi], m.Unit, m.Digits), Sub: where(s.Worst)})
		}
		if first != last {
			d := last.Vals[mi] - first.Vals[mi]
			cls := ""
			if math.Abs(d) > 1e-9 {
				cls = "down"
				if d > 0 {
					cls = "up"
				}
			}
			sum.Items = append(sum.Items, ixKV{K: "Variação no período", V: fmtDiff(d, m.Unit, m.Digits), Sub: "de " + FormatValue(first.Vals[mi], m.Unit, m.Digits), Cls: cls})
		}
		return sum
	}
	sum.Items = append(sum.Items, ixKV{K: "Média", V: FormatValue(s.Avg, m.Unit, m.Digits), Sub: fmt.Sprintf("%d %s", s.N, plural(s.N, "partida", "partidas"))})
	if s.Best != nil {
		sum.Items = append(sum.Items, ixKV{K: "Melhor", V: FormatValue(s.Best.Vals[mi], m.Unit, m.Digits), Sub: where(s.Best), Cls: "up"})
	}
	if s.Worst != nil {
		sum.Items = append(sum.Items, ixKV{K: "Pior", V: FormatValue(s.Worst.Vals[mi], m.Unit, m.Digits), Sub: where(s.Worst)})
	}
	if s.Recent != nil && s.Prev != nil {
		d := *s.Recent - *s.Prev
		cls := ""
		if math.Abs(d) > 1e-9 {
			cls = "down"
			if m.Better(*s.Recent, *s.Prev) {
				cls = "up"
			}
		}
		sum.Items = append(sum.Items, ixKV{K: "Últimas 5 vs. 5 antes", V: fmtDiff(d, m.Unit, m.Digits), Sub: "média " + FormatValue(*s.Recent, m.Unit, m.Digits), Cls: cls})
	}
	return sum
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func buildTrend(in *stats.Insights) *ixTrend {
	pts := in.Points
	n := len(pts)
	if n < 2 {
		return nil // com uma partida só não há tendência para mostrar
	}
	t := &ixTrend{}
	for _, p := range pts {
		if p.Banned {
			t.Banned = true
			break
		}
	}
	periods := []int{}
	for _, k := range []int{10, 20, 30} {
		if k < n {
			periods = append(periods, k)
		}
	}
	periods = append(periods, 0)
	if len(periods) > 1 {
		for _, k := range periods {
			label := fmt.Sprintf("%d", k)
			if k == 0 {
				label = "Todas"
			}
			t.Periods = append(t.Periods, ixPeriod{N: k, Label: label, On: k == 0})
		}
	}
	for mi, m := range stats.Metrics {
		if in.Have[mi] == 0 {
			continue
		}
		tm := ixTrendMetric{ID: m.ID, Label: m.Label, Group: m.Group, Ours: m.Ours, Note: m.Note, Rolling: m.Rolling, Svg: trendSVG(pts, mi)}
		for _, k := range periods {
			s := trendSums(pts, mi, k)
			s.On = k == 0
			tm.Sums = append(tm.Sums, s)
		}
		t.Metrics = append(t.Metrics, tm)
	}
	if len(t.Metrics) == 0 {
		return nil
	}
	// A primeira métrica com dado fica ativa; o Leetify Rating vem primeiro na lista.
	t.Metrics[0].On = true
	return t
}

// ---------- mapas, modos, duplas ----------

type barKind struct {
	ID, Label string
}

func groupBars(groups []stats.Group, kind string, icons bool, label func(string) string, cap int) []ixBar {
	if cap > 0 && len(groups) > cap {
		groups = groups[:cap]
	}
	var out []ixBar
	for _, g := range groups {
		it := ixBar{Label: label(g.Key), Has: true}
		if icons {
			it.Icon = mapIcon(g.Key)
		}
		wr, _ := g.WinRate()
		detail := fmt.Sprintf("%d %s · %s de vitórias", g.N, plural(g.N, "partida", "partidas"), pct(g.Wins, g.N))
		switch kind {
		case "n":
			it.Val, it.Text, it.Cls = float64(g.N), strconv.Itoa(g.N), "acc"
		case "wr":
			it.Val, it.Text = wr*100, pct(g.Wins, g.N)
			it.Cls = winCls(wr >= 0.5)
		case "rt":
			if g.Rating != nil {
				it.Val, it.Text = *g.Rating, FormatValue(*g.Rating, stats.UnitSigned, 3)
				it.Cls = winCls(*g.Rating >= 0)
			} else {
				it.Has, it.Text = false, "—"
			}
		case "kd":
			if g.KD != nil {
				it.Val, it.Text = *g.KD, FormatValue(*g.KD, stats.UnitPlain, 2)
				it.Cls = winCls(*g.KD >= 1)
			} else {
				it.Has, it.Text = false, "—"
			}
		}
		it.Tip = label(g.Key) + " · " + detail
		if g.Rating != nil {
			it.Tip += " · rating médio " + FormatValue(*g.Rating, stats.UnitSigned, 3)
		}
		if g.KD != nil {
			it.Tip += " · K/D " + FormatValue(*g.KD, stats.UnitPlain, 2)
		}
		out = append(out, it)
	}
	return out
}

func winCls(good bool) string {
	if good {
		return "win"
	}
	return "loss"
}

func groupTabs(id, label string, groups []stats.Group, icons bool, name func(string) string, cap int, kinds []barKind) *ixTabs {
	if len(groups) == 0 {
		return nil
	}
	t := &ixTabs{ID: id, Label: label}
	zero, hundred, half, one := 0.0, 100.0, 50.0, 1.0
	for i, k := range kinds {
		var o ixBarOpt
		switch k.ID {
		case "wr":
			o = ixBarOpt{Min: &zero, Max: &hundred, Ref: &half}
		case "kd":
			o = ixBarOpt{Min: &zero, Ref: &one}
		case "n":
			o = ixBarOpt{Min: &zero}
		}
		svg := hbars(label+": "+k.Label, groupBars(groups, k.ID, icons, name, cap), o)
		t.Tabs = append(t.Tabs, ixTab{ID: k.ID, Label: k.Label, On: i == 0, HTML: svg})
	}
	return t
}

// ---------- mapa de calor: dia da semana x horário ----------

func heatSVG(in *stats.Insights, mode string) template.HTML {
	const left, top, cw, ch, gap = 40.0, 20.0, 50.0, 26.0, 3.0
	w, h := left+float64(stats.Bands)*(cw+gap), top+7*(ch+gap)
	maxN, maxAbs := 0, 1e-9
	for d := range 7 {
		for b := range stats.Bands {
			a := in.Heat[d][b]
			maxN = max(maxN, a.N)
			if a.Rating != nil {
				maxAbs = math.Max(maxAbs, math.Abs(*a.Rating))
			}
		}
	}
	var s strings.Builder
	fmt.Fprintf(&s, `<svg class="ix-heat ix-plot" viewBox="0 0 %s %s" role="group" aria-label="Partidas por dia da semana e faixa de horário, horário de Brasília">`, cf(w), cf(h))
	for b := range stats.Bands {
		fmt.Fprintf(&s, `<text class="ix-axis" x="%s" y="12" text-anchor="middle">%s</text>`, cf(left+float64(b)*(cw+gap)+cw/2), esc(stats.BandLabels[b]))
	}
	first := true
	for d := range 7 {
		y := top + float64(d)*(ch+gap)
		fmt.Fprintf(&s, `<text class="ix-axis" x="2" y="%s">%s</text>`, cf(y+ch/2+4), stats.DayLabels[d])
		for b := range stats.Bands {
			a := in.Heat[d][b]
			x := left + float64(b)*(cw+gap)
			cls, op, txt := "empty", 0.0, ""
			tip := fmt.Sprintf("%s · %s · sem partidas", stats.DayNames[d], stats.BandLabels[b])
			if a.N > 0 {
				wr, _ := a.WinRate()
				tip = fmt.Sprintf("%s · %s · %d %s · %s de vitórias", stats.DayNames[d], stats.BandLabels[b], a.N, plural(a.N, "partida", "partidas"), pct(a.Wins, a.N))
				if a.Rating != nil {
					tip += " · rating médio " + FormatValue(*a.Rating, stats.UnitSigned, 3)
				}
				switch mode {
				case "wr":
					cls, op, txt = winCls(wr >= 0.5), 0.2+0.4*math.Min(1, math.Abs(wr-0.5)*2), pct(a.Wins, a.N)
				case "rt":
					if a.Rating != nil {
						cls, op, txt = winCls(*a.Rating >= 0), 0.2+0.4*math.Min(1, math.Abs(*a.Rating)/maxAbs), FormatValue(*a.Rating, stats.UnitSigned, 2)
					} else {
						cls, txt = "empty", "—"
					}
				default:
					cls, op, txt = "acc", 0.15+0.45*float64(a.N)/float64(max(maxN, 1)), strconv.Itoa(a.N)
				}
			}
			attr := ""
			if first {
				attr, first = ` tabindex="0"`, false
			}
			fmt.Fprintf(&s, `<g class="ix-tip ix-cellg" role="img" aria-label="%s"%s><rect class="ix-cell %s" x="%s" y="%s" width="%s" height="%s" rx="5" fill-opacity="%s"/>`,
				esc(tip), attr, cls, cf(x), cf(y), cf(cw), cf(ch), strconv.FormatFloat(op, 'f', 2, 64))
			if txt != "" {
				fmt.Fprintf(&s, `<text class="ix-celltxt" x="%s" y="%s" text-anchor="middle">%s</text>`, cf(x+cw/2), cf(y+ch/2+4), esc(txt))
			}
			s.WriteString(`</g>`)
		}
	}
	s.WriteString(`</svg>`)
	return template.HTML(s.String())
}

// ---------- sequência e linha do tempo ----------

func seqSVG(in *stats.Insights) template.HTML {
	pts := in.Points
	const per, cell, step = 24, 12.0, 15.0
	rows := (len(pts) + per - 1) / per
	var s strings.Builder
	fmt.Fprintf(&s, `<svg class="ix-seq ix-plot" viewBox="0 0 %s %s" role="group" aria-label="Resultado de cada partida, da mais antiga para a mais nova">`, cf(per*step), cf(float64(rows)*step))
	for i, p := range pts {
		cls := map[string]string{"win": "w", "loss": "l"}[p.Outcome]
		if cls == "" {
			cls = "t"
		}
		if p.Banned {
			cls += " b"
		}
		attr := ""
		if i == len(pts)-1 {
			attr = ` tabindex="0"`
		}
		tip := fmt.Sprintf("%s · %s · %s", MapName(p.Map), shortDT(p.At), outcomeText(p))
		if p.Banned {
			tip += " · tinha jogador banido"
		}
		fmt.Fprintf(&s, `<rect class="ix-tip ix-sq %s" x="%s" y="%s" width="%s" height="%s" rx="3" role="img" aria-label="%s"%s/>`,
			cls, cf(float64(i%per)*step), cf(float64(i/per)*step), cf(cell), cf(cell), esc(tip), attr)
	}
	s.WriteString(`</svg>`)
	return template.HTML(s.String())
}

func timelineSVG(in *stats.Insights) template.HTML {
	pts := in.Points
	if len(pts) == 0 {
		return ""
	}
	const w, h, l, r = 720.0, 78.0, 16.0, 16.0
	t0, t1 := pts[0].At, pts[len(pts)-1].At
	span := t1.Sub(t0).Seconds()
	x := func(t time.Time) float64 {
		if span <= 0 {
			return w / 2
		}
		return l + t.Sub(t0).Seconds()/span*(w-l-r)
	}
	var s strings.Builder
	fmt.Fprintf(&s, `<svg class="ix-timeline ix-plot" viewBox="0 0 %s %s" role="group" aria-label="Linha do tempo das partidas, de %s a %s, com as que tinham jogador banido marcadas">`, cf(w), cf(h), fullD(t0), fullD(t1))
	fmt.Fprintf(&s, `<line class="ix-axisline" x1="%s" x2="%s" y1="50" y2="50"/>`, cf(l), cf(w-r))
	for _, p := range pts {
		if !p.Banned {
			fmt.Fprintf(&s, `<line class="ix-tick" x1="%s" x2="%s" y1="44" y2="56"/>`, cf(x(p.At)), cf(x(p.At)))
		}
	}
	first := true
	for _, p := range pts {
		if !p.Banned {
			continue
		}
		attr := ""
		if first {
			attr, first = ` tabindex="0"`, false
		}
		tip := fmt.Sprintf("%s · %s · %s · tinha jogador banido", MapName(p.Map), shortDT(p.At), outcomeText(p))
		fmt.Fprintf(&s, `<g class="ix-tip ix-flag" role="img" aria-label="%s"%s><line x1="%s" x2="%s" y1="14" y2="50"/><circle class="%s" cx="%s" cy="14" r="6"/></g>`,
			esc(tip), attr, cf(x(p.At)), cf(x(p.At)), map[string]string{"win": "w", "loss": "l"}[p.Outcome], cf(x(p.At)))
	}
	fmt.Fprintf(&s, `<text class="ix-axis" x="%s" y="72">%s</text><text class="ix-axis" x="%s" y="72" text-anchor="end">%s</text></svg>`, cf(l), shortD(t0), cf(w-r), shortD(t1))
	return template.HTML(s.String())
}

// ---------- montagem ----------

func tabsFromVariants(id, label string, tabs []ixTab) *ixTabs {
	if len(tabs) == 0 {
		return nil
	}
	return &ixTabs{ID: id, Label: label, Tabs: tabs}
}

func buildInsights(d pageData, p *stats.Player) *ixData {
	in := p.Insights
	all := d.V.Ranked()
	x := &ixData{}
	if p.Profile != nil {
		x.Rating = tiles(all, p, ratingDefs)
		x.Aim = tiles(all, p, aimDefs)
		x.Util = tiles(all, p, utilDefs)
		x.Trades = tiles(all, p, tradeDefs)
		x.Open = openBars(all, p)
		x.CT = ctBars(all, p)
		x.Ranks = ranksFor(all, p)
	}
	x.Banned = buildBanned(p, in)
	if in == nil {
		return x
	}
	x.Matches = len(in.Points)
	x.Trend = buildTrend(in)
	x.Seq = seqSVG(in)
	x.BestWin, x.WorstRun = in.Streaks.BestWin, in.Streaks.WorstRun
	x.Nades = nadeBars(in)
	x.CTOurs = ctBarsOurs(in)

	// multi-kills por período
	periods := []int{}
	for _, k := range []int{10, 20, 30} {
		if k < len(in.Points) {
			periods = append(periods, k)
		}
	}
	periods = append(periods, 0)
	mt := &ixTabs{ID: "multi", Label: "Período dos multi-kills"}
	zero := 0.0
	for _, k := range periods {
		a := stats.Aggregate(in.Last(k))
		label, id := fmt.Sprintf("Últimas %d", k), strconv.Itoa(k)
		if k == 0 {
			label, id = "Todas", "all"
		}
		names := [5]string{"1 kill", "2 kills", "3 kills", "4 kills", "ACE (5)"}
		var items []ixBar
		for i := range 5 {
			it := ixBar{Label: names[i], Has: true, Val: float64(a.Multi[i]), Text: strconv.Itoa(a.Multi[i]), Cls: "acc"}
			avg := float64(a.Multi[i]) / float64(max(a.N, 1))
			it.Tip = fmt.Sprintf("%s · %d %s em %d %s · %s por partida", names[i], a.Multi[i], plural(a.Multi[i], "round", "rounds"), a.N, plural(a.N, "partida", "partidas"), fixed(avg, 2))
			if i >= 3 {
				it.Cls = "gold"
			}
			items = append(items, it)
		}
		mt.Tabs = append(mt.Tabs, ixTab{ID: id, Label: label, On: k == 0, HTML: hbars("Rounds com 1 a 5 kills, "+strings.ToLower(label), items, ixBarOpt{Min: &zero})})
	}
	if len(mt.Tabs) > 1 {
		x.Multi = mt
	} else if len(mt.Tabs) == 1 {
		mt.Tabs[0].On = true
		x.Multi = mt
	}

	kinds := []barKind{{"n", "Partidas"}, {"wr", "Aproveitamento"}, {"rt", "Rating médio"}}
	x.Maps = groupTabs("maps", "Mapas", in.Maps, true, MapName, maxMapBars, kinds)
	x.Modes = groupTabs("modes", "Modos de jogo", in.Modes, false, DataSourceLabel, 0, append(kinds, barKind{"kd", "K/D"}))

	x.Heat = tabsFromVariants("heat", "Quando joga", []ixTab{
		{ID: "n", Label: "Partidas", On: true, HTML: heatSVG(in, "n")},
		{ID: "wr", Label: "Aproveitamento", HTML: heatSVG(in, "wr")},
		{ID: "rt", Label: "Rating médio", HTML: heatSVG(in, "rt")},
	})
	x.Mates = matesTabs(d, p)
	return x
}

func matesTabs(d pageData, p *stats.Player) *ixTabs {
	var wins, plain []ixBar
	zero, hundred, half := 0.0, 100.0, 50.0
	for i, m := range p.Mates {
		if i >= maxMates {
			break
		}
		q := d.Player(m.ID)
		if q == nil {
			continue
		}
		tip := fmt.Sprintf("%s · %d %s juntos", q.Name, m.Matches, plural(m.Matches, "partida", "partidas"))
		plain = append(plain, ixBar{Label: q.Name, Has: true, Val: float64(m.Matches), Text: strconv.Itoa(m.Matches), Cls: "acc", Tip: tip})
		if m.WinsKnown && m.Matches > 0 {
			wr := float64(m.Wins) / float64(m.Matches)
			wins = append(wins, ixBar{Label: q.Name, Has: true, Val: wr * 100, Text: pct(m.Wins, m.Matches), Cls: winCls(wr >= 0.5),
				Tip: tip + " · " + pct(m.Wins, m.Matches) + " de vitórias"})
		}
	}
	if len(plain) == 0 {
		return nil
	}
	t := &ixTabs{ID: "mates", Label: "Duplas"}
	t.Tabs = append(t.Tabs, ixTab{ID: "n", Label: "Partidas juntos", On: true, HTML: hbars("Partidas juntos", plain, ixBarOpt{Min: &zero})})
	if len(wins) > 0 {
		t.Tabs = append(t.Tabs, ixTab{ID: "wr", Label: "Aproveitamento", HTML: hbars("Aproveitamento junto", wins, ixBarOpt{Min: &zero, Max: &hundred, Ref: &half})})
	}
	return t
}

func nadeBars(in *stats.Insights) template.HTML {
	a := in.All
	if a.Full == 0 {
		return ""
	}
	zero := 0.0
	var items []ixBar
	for _, g := range []struct {
		label string
		n     int
		cls   string
	}{{"Flashbang", a.Flash, "acc"}, {"HE", a.HE, "loss"}, {"Molotov", a.Molotov, "gold"}, {"Smoke", a.Smoke, "tie"}} {
		v := float64(g.n) / float64(a.Full)
		items = append(items, ixBar{Label: g.label, Has: true, Val: v, Text: fixed(v, 1), Cls: g.cls,
			Tip: fmt.Sprintf("%s · %s por partida · %d em %d %s", g.label, fixed(v, 2), g.n, a.Full, plural(a.Full, "partida", "partidas"))})
	}
	return hbars("Granadas jogadas por partida", items, ixBarOpt{Min: &zero})
}

func openBars(all []*stats.Player, p *stats.Player) template.HTML {
	zero, hundred := 0.0, 100.0
	var items []ixBar
	for _, d := range openDefs {
		v := d.Get(p)
		if !valid(v) {
			continue
		}
		sq := squadOf(all, d.Get)
		it := ixBar{Label: strings.NewReplacer(" Success", "", "Opening ", "").Replace(d.Label), Has: true, Val: *v, Text: valText(*v, d), Cls: "acc"}
		if strings.HasPrefix(d.Label, "T ") {
			it.Cls = "gold"
		}
		it.Tip = d.Label + " · " + valText(*v, d)
		if sq.N > 0 {
			m := sq.Avg
			it.Mark = &m
			it.Tip += " · média da matilha " + valText(sq.Avg, d)
		}
		items = append(items, it)
	}
	return hbars("Opening: CT e T, com a média da matilha em traço", items, ixBarOpt{Min: &zero, Max: &hundred})
}

func ctBars(all []*stats.Player, p *stats.Player) template.HTML {
	var items []ixBar
	add := func(label string, v *float64, cls string, get func(*stats.Player) *float64) {
		if !valid(v) {
			return
		}
		it := ixBar{Label: label, Has: true, Val: *v, Text: FormatValue(*v, stats.UnitSigned, 3), Cls: cls}
		it.Tip = label + " · " + it.Text
		if get != nil {
			if sq := squadOf(all, get); sq.N > 0 {
				m := sq.Avg
				it.Mark = &m
				it.Tip += " · média da matilha " + FormatValue(sq.Avg, stats.UnitSigned, 3)
			}
		}
		items = append(items, it)
	}
	if p.Profile != nil {
		add("CT", p.Profile.Rating.CTLeetify, "ct", prof(func(q *leetify.Profile) *float64 { return q.Rating.CTLeetify }))
		add("T", p.Profile.Rating.TLeetify, "t", prof(func(q *leetify.Profile) *float64 { return q.Rating.TLeetify }))
	}
	return hbars("Leetify Rating por lado: CT e T, com a média da matilha em traço", items, ixBarOpt{})
}

func ctBarsOurs(in *stats.Insights) template.HTML {
	if in == nil {
		return ""
	}
	var items []ixBar
	add := func(label string, v *float64, cls string) {
		if v == nil || !valid(v) {
			return
		}
		items = append(items, ixBar{Label: label, Has: true, Val: *v, Text: FormatValue(*v, stats.UnitSigned, 3), Cls: cls,
			Tip: label + " · rating médio por lado nas partidas · " + FormatValue(*v, stats.UnitSigned, 3)})
	}
	add("CT", in.All.CT, "ct")
	add("T", in.All.T, "t")
	return hbars("Rating médio por lado nas partidas, "+stats.Version, items, ixBarOpt{})
}

func rkp(all []*stats.Player, p *stats.Player, get func(*stats.Player) *float64) string {
	if n, of := rankOf(all, p, get, true); n > 0 && of > 1 {
		return ordinal(n, of)
	}
	return ""
}

func ranksFor(all []*stats.Player, p *stats.Player) []ixRank {
	var out []ixRank
	r := p.Profile.Ranks
	rk := func(get func(*leetify.Profile) *float64, higher bool) string {
		g := prof(get)
		if n, of := rankOf(all, p, g, higher); n > 0 && of > 1 {
			return ordinal(n, of)
		}
		return ""
	}
	if valid(r.Premier) {
		out = append(out, ixRank{Label: "Premier", Value: template.HTML(`<span class="prem ` + PremierTier(r.Premier) + `">` + esc(FormatValue(*r.Premier, stats.UnitPremier, 0)) + `</span>`),
			Rank: rk(func(q *leetify.Profile) *float64 { return q.Ranks.Premier }, true)})
	}
	if p.Faceit != nil {
		out = append(out, ixRank{Label: "FACEIT", Value: template.HTML(esc(fmt.Sprintf("%d Elo", p.Faceit.Elo))), Sub: fmt.Sprintf("Nível %d", p.Faceit.Level),
			Rank: rkp(all, p, func(q *stats.Player) *float64 {
				if q.Faceit == nil {
					return nil
				}
				v := float64(q.Faceit.Elo)
				return &v
			})})
	} else if valid(r.FaceitElo) || valid(r.Faceit) {
		v, sub := "—", ""
		if valid(r.FaceitElo) {
			v = FormatValue(*r.FaceitElo, stats.UnitPremier, 0) + " Elo"
		}
		if valid(r.Faceit) {
			sub = "Nível " + FormatValue(*r.Faceit, stats.UnitInt, 0)
		}
		out = append(out, ixRank{Label: "FACEIT", Value: template.HTML(esc(v)), Sub: sub, Rank: rk(func(q *leetify.Profile) *float64 { return q.Ranks.FaceitElo }, true)})
	}
	if valid(r.Wingman) && *r.Wingman > 0 {
		n := int(math.Round(*r.Wingman))
		out = append(out, ixRank{Label: "Wingman", Value: template.HTML(esc(SkillGroupName(n))), Icon: fmt.Sprintf("/s/ranks/wm%d.webp", max(0, min(18, n)))})
	}
	if valid(r.Renown) && *r.Renown > 0 {
		out = append(out, ixRank{Label: "Renown", Value: template.HTML(esc(FormatValue(*r.Renown, stats.UnitPremier, 0))),
			Rank: rk(func(q *leetify.Profile) *float64 { return q.Ranks.Renown }, true)})
	}
	if valid(r.Leetify) {
		out = append(out, ixRank{Label: "Leetify Rating", Value: template.HTML(esc(FormatValue(*r.Leetify, stats.UnitSigned, 2))),
			Rank: rk(func(q *leetify.Profile) *float64 { return q.Ranks.Leetify }, true)})
	}
	// Contas nossas e da Steam, com a posição na matilha.
	rp := func(get func(*stats.Player) *float64) string {
		if n, of := rankOf(all, p, get, true); n > 0 && of > 1 {
			return ordinal(n, of)
		}
		return ""
	}
	if p.HLTV1 != nil {
		out = append(out, ixRank{Label: "HLTV Rating 1.0", Value: template.HTML(esc(FormatValue(*p.HLTV1, stats.UnitPlain, 2))), Sub: stats.Version,
			Rank: rp(func(q *stats.Player) *float64 { return q.HLTV1 })})
	}
	if p.ADR != nil {
		out = append(out, ixRank{Label: "ADR", Value: template.HTML(esc(FormatValue(*p.ADR, stats.UnitPlain, 1))), Sub: stats.Version,
			Rank: rp(func(q *stats.Player) *float64 { return q.ADR })})
	}
	if p.KD != nil {
		out = append(out, ixRank{Label: "K/D recente", Value: template.HTML(esc(FormatValue(*p.KD, stats.UnitPlain, 2))),
			Rank: rp(func(q *stats.Player) *float64 { return q.KD })})
	}
	if p.SteamHas() {
		out = append(out, ixRank{Label: "K/D de carreira", Value: template.HTML(esc(fmt.Sprintf("%.2f", p.SteamCS.KD()))), Sub: "Steam",
			Rank: rp(func(q *stats.Player) *float64 {
				if !q.SteamHas() {
					return nil
				}
				v := q.SteamCS.KD()
				return &v
			})})
	}
	if p.SteamCS != nil && p.SteamCS.HasTime {
		out = append(out, ixRank{Label: "Horas em 2 semanas", Value: template.HTML(esc(fmt.Sprintf("%.1f h", p.SteamCS.Hours2W()))), Sub: "Steam",
			Rank: rp(func(q *stats.Player) *float64 {
				if q.SteamCS == nil || !q.SteamCS.HasTime {
					return nil
				}
				v := q.SteamCS.Hours2W()
				return &v
			})})
	}
	return out
}

func buildBanned(p *stats.Player, in *stats.Insights) *ixBanned {
	b := &ixBanned{}
	if p.Profile != nil {
		for _, ban := range p.Profile.Bans {
			since := ""
			if t, err := time.Parse(time.RFC3339, ban.BannedSince); err == nil {
				since = fullD(t)
			}
			b.Bans = append(b.Bans, ixProfileBan{Platform: ban.Platform, Nick: ban.PlatformNickname, Since: since})
		}
	}
	if in == nil {
		if len(b.Bans) == 0 {
			return nil
		}
		return b
	}
	bn := in.Banned
	b.Count, b.Total = bn.Count, bn.Total
	b.Pct = pct(bn.Count, bn.Total)
	b.Few = bn.Count < 5
	b.Timeline = timelineSVG(in)
	row := func(label string, with, without string, w, wo *float64, higher bool) {
		c := ixCmp{Label: label, With: with, Without: without}
		if w != nil && wo != nil && valid(w) && valid(wo) && *w != *wo {
			if (*w > *wo) == higher {
				c.Better = "with"
			} else {
				c.Better = "without"
			}
		}
		b.Cmp = append(b.Cmp, c)
	}
	if bn.Count > 0 {
		wa, wo := bn.With, bn.Without
		wr1, _ := wa.WinRate()
		wr2, _ := wo.WinRate()
		row("Partidas", strconv.Itoa(wa.N), strconv.Itoa(wo.N), nil, nil, true)
		row("Vitórias", fmt.Sprintf("%d (%s)", wa.Wins, pct(wa.Wins, wa.N)), fmt.Sprintf("%d (%s)", wo.Wins, pct(wo.Wins, wo.N)), ptrF(wr1), ptrIf(wo.N > 0, wr2), true)
		row("Derrotas", fmt.Sprintf("%d (%s)", wa.Losses, pct(wa.Losses, wa.N)), fmt.Sprintf("%d (%s)", wo.Losses, pct(wo.Losses, wo.N)), nil, nil, false)
		row("K/D", FormatPtr(wa.KD, stats.UnitPlain, 2), FormatPtr(wo.KD, stats.UnitPlain, 2), wa.KD, wo.KD, true)
		row("Rating médio", FormatPtr(wa.Rating, stats.UnitSigned, 3), FormatPtr(wo.Rating, stats.UnitSigned, 3), wa.Rating, wo.Rating, true)
		row("DPR médio", FormatPtr(wa.DPR, stats.UnitPlain, 1), FormatPtr(wo.DPR, stats.UnitPlain, 1), wa.DPR, wo.DPR, true)
	}
	for i, pt := range bn.List {
		m := pt.M
		bm := ixBanMatch{Date: shortDT(pt.At), Map: MapName(pt.Map), Source: DataSourceLabel(pt.Source),
			Score: fmt.Sprintf("%d–%d", pt.Mine, pt.Theirs), Outcome: pt.Outcome,
			Rating: FormatPtr(m.Rating, stats.UnitSigned, 3), KD: kdText(m.Kills, m.Deaths)}
		if i < bannedListShown {
			b.List = append(b.List, bm)
		} else {
			b.More = append(b.More, bm)
		}
	}
	return b
}

func kdText(k, d int) string {
	if d == 0 {
		return strconv.Itoa(k)
	}
	return fixed(float64(k)/float64(d), 2)
}

func ptrF(v float64) *float64 { return &v }
func ptrIf(ok bool, v float64) *float64 {
	if !ok {
		return nil
	}
	return &v
}
