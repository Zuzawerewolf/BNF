package web

import (
	"cmp"
	"fmt"
	"html/template"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/facts"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/steam"
	"github.com/Zuzawerewolf/BNF/internal/store"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

type clipCtx struct {
	C    allstar.Clip
	D    pageData
	Hero bool // clip da semana: vídeo grande, sem filtro
}

type subCtx struct {
	C    subs.Clip
	D    pageData
	Home bool // na faixa dos gravados em casa: sem id, que fica com o cartão da lista
}

type highlight struct {
	Label string
	P     *stats.Player
	P2    *stats.Player
	Value string
	Sub   string
}

type statLine struct {
	Label string
	Value string
	Cmp   string // "up", "down" ou ""
}

type pageData struct {
	Title   string
	Desc    string
	Path    string
	Nav     string
	V       *stats.View
	Now     time.Time
	CSS     string
	JS      string
	Marking bool   // a bot está ligada e dá para marcar partida com cheater
	ChartJS string // gráficos interativos; só as páginas de jogador carregam
	BaseURL string
	Bot     string

	Highlights  []highlight
	Feed        []stats.FeedItem
	Unavailable []*stats.Player
	Rankings    []stats.Ranking
	Components  []stats.ScoreComponent

	P        *stats.Player
	Bars     []barLine
	Leetify  []statLine
	Ours     []statLine
	Recent   []store.PlayerMatch
	Older    []store.PlayerMatch
	SkillMap []skillMap
	Radar    template.HTML
	Ix       *ixData // gráficos e números extras do perfil (charts.go)
	Ring     template.HTML

	MapSummary *mapSummary
	MapRows    []mapRow
	MapID      string

	Mine []allstar.Clip

	// Subs são os clipes mandados à mão; MineSubs, os da pessoa da página.
	Subs []subs.Clip
	// Seen é quantas vezes cada clip foi tocado no site, pela chave c-<id> ou m-<id>.
	Seen     map[string]int
	MineSubs []subs.Clip
	Upload   bool
	BotLink  string
	Form     *formState

	Playing []*stats.Player
	Facts   []facts.Fact
	// MixKings é quem mais ganhou mix, para a página /mix.
	MixKings []mixKing
	// MixElo é o Elo de mix de cada um, do maior para o menor.
	MixElo []mixKing
	// WeekClips são os melhores clips dos últimos 7 dias, para a home.
	WeekClips []allstar.Clip
	// Best é o pódio de melhores individualmente (maior Leetify Rating numa partida recente) da home.
	Best []stats.BestMatch
	// Squad é o pódio das melhores partidas da matilha por ganho médio de pontos de Premier.
	Squad  []stats.SquadMatch
	Match  *matchView
	Banned []stats.BannedOpp

	Mixes []mix.Mix
	Mix   *mix.Mix
	// TGPhotos é a foto do Telegram de quem jogou mix sem Steam, pelo id do Telegram.
	TGPhotos map[int64]string
	MixClips []subs.Clip

	SuggestOK  bool
	SuggestErr string
	// Partidas é a página /partidas, com os filtros.
	Partidas partidasPage
	// Lances são as partidas da página /lances.
	Lances []lanceMatch
	Pro    *proView

	// Cases é a lista do Overwatch, Case o caso da página e OW o formulário de envio.
	Cases []owCase
	Case  *owCase
	OW    *owForm
}

// TGPhoto é a foto do Telegram de alguém do mix, ou "".
func (d pageData) TGPhoto(id int64) string { return d.TGPhotos[id] }

// mixSide é um dos lados de um jogo na chave.
type mixSide struct {
	I                           int
	Name                        string
	Score                       int
	Known, Won, Lost, ShowScore bool
}

func mixSideOf(m *mix.Mix, team, winner, score int, scored bool) mixSide {
	s := mixSide{I: team, Score: score, ShowScore: scored}
	if team >= 0 && team < len(m.Teams) {
		s.Known, s.Name = true, m.Teams[team].Name
		s.Won = winner >= 0 && winner == team
		s.Lost = winner >= 0 && winner != team
	}
	return s
}

// seasonList escreve as temporadas do Premier: "1, 2 e 3".
func seasonList(ns []int) string {
	ns = slices.Clone(ns)
	slices.Sort(ns)
	parts := make([]string, len(ns))
	for i, n := range ns {
		parts[i] = strconv.Itoa(n)
	}
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " e " + parts[len(parts)-1]
}

// milhar escreve 123312 como 123.312.
func milhar(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func mixState(st string) string {
	switch st {
	case mix.StateOpen:
		return "lista aberta"
	case mix.StateDraft:
		return "capitães escolhendo"
	case mix.StateClosed:
		return "em jogo"
	case mix.StateDone:
		return "encerrado"
	case mix.StateCanceled:
		return "cancelado"
	}
	return st
}

// SiteViews é quantas vezes o clip foi tocado aqui no site.
func (d pageData) SiteViews(key string) int { return d.Seen[key] }

// SubWho é o nome de quem fez a jogada de um clipe manual.
func (d pageData) SubWho(c subs.Clip) string {
	if p := d.V.ByID[c.SteamID]; p != nil {
		return p.Name
	}
	if c.ByName != "" {
		return c.ByName
	}
	return "Alguém da matilha"
}

// rankedSubs tira os clipes mandados por quem está fora do ranking, que ficam só no perfil dele.
func rankedSubs(v *stats.View, in []subs.Clip) []subs.Clip {
	if v == nil {
		return in
	}
	return slices.DeleteFunc(slices.Clone(in), func(c subs.Clip) bool {
		p := v.ByID[c.SteamID]
		return p != nil && p.Unranked
	})
}

// Pack é a fila de rostos da home: a matilha sem quem está fora do ranking.
func (d pageData) Pack() []*stats.Player {
	var out []*stats.Player
	for _, p := range d.V.Players {
		if !p.Unranked {
			out = append(out, p)
		}
	}
	return out
}

// Members é a matilha sem os convidados, para o formulário.
func (d pageData) Members() []*stats.Player {
	var out []*stats.Player
	for _, p := range d.V.Players {
		if !p.Guest {
			out = append(out, p)
		}
	}
	return out
}

type mapSummary struct {
	Matches, Wins int
	Best, Worst   *stats.GroupMap
}

type mapRow struct {
	P       *stats.Player
	Matches int
	Wins    int
	Rating  *float64
}

// summarizeMaps só considera mapa com 10 partidas ou mais para melhor e pior.
func summarizeMaps(ms []stats.GroupMap) *mapSummary {
	if len(ms) == 0 {
		return nil
	}
	s := &mapSummary{}
	for i := range ms {
		m := &ms[i]
		s.Matches += m.Matches
		s.Wins += m.Wins
		if m.Matches < 10 {
			continue
		}
		if s.Best == nil || m.Wins*s.Best.Matches > s.Best.Wins*m.Matches {
			s.Best = m
		}
		if s.Worst == nil || m.Wins*s.Worst.Matches < s.Worst.Wins*m.Matches {
			s.Worst = m
		}
	}
	if s.Best == s.Worst {
		s.Worst = nil
	}
	return s
}

// mapBoard lista todo mundo que jogou nesse mapa, do que mais jogou para o que menos jogou.
// Quem está fora do ranking não entra.
func mapBoard(v *stats.View, name string) []mapRow {
	var rows []mapRow
	for _, p := range v.Players {
		if p.Unranked {
			continue
		}
		for _, m := range p.Maps {
			if m.Map != name || m.Matches == 0 {
				continue
			}
			rows = append(rows, mapRow{P: p, Matches: m.Matches, Wins: m.Wins, Rating: m.Rating})
		}
	}
	slices.SortFunc(rows, func(a, b mapRow) int {
		ar, br := -1.0, -1.0
		if a.Rating != nil {
			ar = *a.Rating
		}
		if b.Rating != nil {
			br = *b.Rating
		}
		return cmp.Or(cmp.Compare(b.Matches, a.Matches), cmp.Compare(br, ar), strings.Compare(a.P.Name, b.P.Name))
	})
	return rows
}

type barLine struct {
	Label string
	Value *float64
	Avg   *float64 // média da matilha inteira (igual em todo perfil), não do jogador
	Diff  string   // jogador menos a média da matilha, ex.: "+12"
	Rank  string   // posição do jogador entre a matilha, ex.: "2º de 6"
}

// barDelta compara o valor do Leetify com a média da matilha. Quem está fora da matilha (convidado)
// recebe só a diferença, sem posição.
func barDelta(all []*stats.Player, p *stats.Player, get func(*stats.Player) *float64, v, avg *float64) (diff, rank string) {
	if !valid(v) || !valid(avg) {
		return "", ""
	}
	diff = fmtDiff(math.Round(*v)-math.Round(*avg), stats.UnitInt, 0)
	if diff == "0" {
		diff = "na média"
	}
	if r, of := rankOf(all, p, get, true); r > 0 && of > 1 {
		rank = ordinal(r, of)
	}
	return diff, rank
}

type skillMap struct {
	Map  string
	Rank int
}

func (d pageData) Player(id string) *stats.Player { return d.V.ByID[id] }

func (d pageData) Ago(t time.Time) string { return ago(t, d.Now) }

var funcs = template.FuncMap{
	"fmt":       FormatPtr,
	"fmtv":      FormatValue,
	"signed":    func(v *float64, d int) string { return FormatPtr(v, stats.UnitSigned, d) },
	"meme":      func(name string) string { return iconURL["memes/"+name+".webp"] },
	"gain":      func(v float64) string { return FormatValue(v, stats.UnitSigned, 0) },
	"int":       func(v *float64) string { return FormatPtr(v, stats.UnitInt, 0) },
	"num":       func(v *float64, d int) string { return FormatPtr(v, stats.UnitPlain, d) },
	"premier":   func(v *float64) string { return FormatPtr(v, stats.UnitPremier, 0) },
	"tier":      PremierTier,
	"mapName":   MapName,
	"mapIcon":   mapIcon,
	"source":    DataSourceLabel,
	"outcome":   OutcomeLabel,
	"letter":    OutcomeLetter,
	"initials":  initials,
	"hue":       hue,
	"pct":       pct,
	"clock":     clock,
	"dt":        dateTime,
	"diff":      func(a, b int) int { return max(a-b, b-a) },
	"sgName":    SkillGroupName,
	"sgIcon":    sgIcon,
	"add":       func(a, b int) int { return a + b },
	"sub":       func(a, b int) int { return a - b },
	"width":     width,
	"spark":     spark,
	"has":       valid,
	"fx":        fx,
	"mctx":      matchCtx,
	"cheatlink": cheatLink,
	"fifa":      cardFor,
	"pos":       func(i int) int { return i + 1 },
	"ptr":       func(v float64) *float64 { return &v },
	"first":     func(n int, xs []stats.RankingEntry) []stats.RankingEntry { return xs[:min(n, len(xs))] },
	"rest":      func(n int, xs []stats.RankingEntry) []stats.RankingEntry { return xs[min(n, len(xs)):] },
	"pctf":      func(v float64) string { return fixed(v*100, 1) + "%" },
	"weight":    func(v float64) string { return fixed(v*100, 0) + "%" },
	"clipctx":   func(c allstar.Clip, d pageData) clipCtx { return clipCtx{C: c, D: d} },
	"clipkey":   allstar.ClipKey,
	"cliphero":  func(c allstar.Clip, d pageData) clipCtx { return clipCtx{C: c, D: d, Hero: true} },
	"clipkind":  clipBadges,
	"dur":       clipDur,
	"day":       clipDay,
	"cliptags":  func(c allstar.Clip) string { return allstar.JoinTags(c.Title, c.Tags) },
	"share":     telegramShare,
	"forward":   clipForward,
	"dictsub":   func(c subs.Clip, d pageData) subCtx { return subCtx{C: c, D: d} },
	"dicthome":  func(c subs.Clip, d pageData) subCtx { return subCtx{C: c, D: d, Home: true} },
	"subtags":   func(c subs.Clip) string { return allstar.JoinTags(c.Title, nil) },
	"subkind":   func(c subs.Clip) []string { return clipBadges(allstar.Clip{Title: c.Title}) },
	"unix":      func(t time.Time) int64 { return t.Unix() },
	"mapname":   MapName,
	"teamicon":  mix.Icon,
	"mixstate":  mixState,
	"mul2":      func(n int) int { return 2 * n },
	"mixmvp": func(m *mix.Mix) string {
		name, n := m.MVP()
		if n == 0 {
			return ""
		}
		if n == 1 {
			return name + " (1 voto)"
		}
		return fmt.Sprintf("%s (%d votos)", name, n)
	},
	"mixside": mixSideOf,
	"lobby":   lobbyOf,
	"mixhora": mixTimesOf,
	"milhar":  milhar,
	"teams":   proTeams,
	"gapv": func(g *float64) float64 {
		if g == nil {
			return 0
		}
		return *g
	},
	"proline": proDetail,
	"nearpros": func(ps []*stats.Player) []*stats.Player {
		var out []*stats.Player
		for _, p := range ps {
			if l := p.LikePro; l != nil && l.Gap != nil && math.Abs(*l.Gap) <= stats.NearGap && !p.Unranked {
				out = append(out, p)
			}
		}
		return out
	},
	"gapword": func(g *float64) string {
		switch {
		case g == nil:
			return ""
		case *g > 0.5:
			return fmt.Sprintf("%.0f atrás", *g)
		case *g < -0.5:
			return fmt.Sprintf("%.0f na frente", -*g)
		}
		return "empatado"
	},
	"toint":   func(f float64) int { return int(f + 0.5) },
	"iconurl": steam.IconURL,
	"since":   func(t time.Time) int { return t.Year() },
	"hrs":     func(m int) string { return fmt.Sprintf("%.0f", float64(m)/60) },
	"seasons": seasonList,
	"plural": func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	},
	"streak": func(n int) string {
		switch {
		case n >= 2:
			return fmt.Sprintf("%d vitórias seguidas", n)
		case n <= -2:
			return fmt.Sprintf("%d derrotas seguidas", -n)
		case n == 1:
			return "ganhou a última"
		case n == -1:
			return "perdeu a última"
		}
		return "empatou a última"
	},
	"kdOf": func(k, d int) string {
		if d == 0 {
			return fmt.Sprint(k)
		}
		return fixed(float64(k)/float64(d), 2)
	},
	"lowdata": func(p *stats.Player) bool { return p.Score != nil && p.Score.LowData },
	"reason": func(p *stats.Player) string {
		switch p.Status {
		case "not_found":
			return "Sem conta no Leetify"
		case "private":
			return "Perfil privado no Leetify"
		}
		return "Leetify fora do ar para esse perfil"
	},
}

var knownMaps = map[string]bool{}

// iconURL leva o arquivo (maps/de_mirage.webp) ao endereço com hash.
// O cache público guarda ícone por um mês; sem o hash a versão antiga continua na tela.
var iconURL = map[string]string{}

func mapIcon(m string) string {
	if !knownMaps[m] {
		return ""
	}
	return iconURL["maps/"+m+".webp"]
}

func sgIcon(r int) string {
	return iconURL[fmt.Sprintf("ranks/sg%d.webp", max(0, min(18, r)))]
}

func width(v *float64, maxv float64) string {
	if !valid(v) || maxv <= 0 {
		return "0%"
	}
	return fixed(math.Max(0, math.Min(100, *v/maxv*100)), 1) + "%"
}

// radar desenha Aim, Positioning e Utility, que o Leetify entrega de 0 a 100.
// O polígono tracejado é a média da matilha. Sem script: o SVG já sai pronto.
func radar(bars []barLine) template.HTML {
	type ax struct {
		label string
		v, a  float64
		hasA  bool
		diff  string
		rank  string
	}
	var axes []ax
	for _, b := range bars {
		if !valid(b.Value) || *b.Value < 0 || *b.Value > 100 {
			continue
		}
		x := ax{label: b.Label, v: *b.Value, diff: b.Diff, rank: b.Rank}
		if valid(b.Avg) && *b.Avg >= 0 && *b.Avg <= 100 {
			x.a, x.hasA = *b.Avg, true
		}
		axes = append(axes, x)
	}
	if len(axes) < 3 {
		return ""
	}
	const cx, cy, r = 100.0, 100.0, 86.0
	n := float64(len(axes))
	pt := func(i int, value float64) (float64, float64) {
		ang := -math.Pi/2 + 2*math.Pi*float64(i)/n
		s := math.Max(0, math.Min(1, value/100))
		return cx + r*s*math.Cos(ang), cy + r*s*math.Sin(ang)
	}
	var grid, mine, avg, legend strings.Builder
	for i, x := range axes {
		gx, gy := pt(i, 100)
		fmt.Fprintf(&grid, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, cx, cy, gx, gy)
		mx, my := pt(i, x.v)
		fmt.Fprintf(&mine, "%.1f,%.1f ", mx, my)
		if x.hasA {
			ax0, ay0 := pt(i, x.a)
			fmt.Fprintf(&avg, "%.1f,%.1f ", ax0, ay0)
		}
		fmt.Fprintf(&legend, `<li><b>%s</b> %s`, template.HTMLEscapeString(x.label), template.HTMLEscapeString(fixed(x.v, 0)))
		if x.hasA {
			fmt.Fprintf(&legend, `<small>média da matilha %s`, template.HTMLEscapeString(fixed(x.a, 0)))
			if x.diff != "" {
				fmt.Fprintf(&legend, ` · %s`, template.HTMLEscapeString(x.diff))
			}
			if x.rank != "" {
				fmt.Fprintf(&legend, ` · %s`, template.HTMLEscapeString(x.rank))
			}
			legend.WriteString(`</small>`)
		}
		legend.WriteString(`</li>`)
	}
	avgPoly := ""
	if avg.Len() > 0 {
		avgPoly = fmt.Sprintf(`<polygon class="avg" points="%s"/>`, strings.TrimSpace(avg.String()))
	}
	key := ""
	if avgPoly != "" {
		key = `<p class="radar-legend"><span><i class="sw me"></i>este perfil</span><span><i class="sw avg"></i>média da matilha (tracejado)</span></p>`
	}
	return template.HTML(fmt.Sprintf(
		`<svg viewBox="4 4 192 192" role="img" aria-label="Rating comparado com a média da matilha"><polygon class="web" points="%s"/>%s%s<polygon class="me" points="%s"/></svg><ul class="radar-key">%s</ul>%s`,
		ringPoints(pt, len(axes), 100), grid.String(), avgPoly, strings.TrimSpace(mine.String()), legend.String(), key))
}

func ringPoints(pt func(int, float64) (float64, float64), n int, value float64) string {
	var b strings.Builder
	for i := range n {
		x, y := pt(i, value)
		fmt.Fprintf(&b, "%.1f,%.1f ", x, y)
	}
	return strings.TrimSpace(b.String())
}

// ring é a taxa de vitória. O Leetify entrega winrate como fração.
func ring(winrate float64) template.HTML {
	if math.IsNaN(winrate) || math.IsInf(winrate, 0) {
		return ""
	}
	f := winrate
	if f > 1 {
		f = f / 100
	}
	f = math.Max(0, math.Min(1, f))
	return template.HTML(fmt.Sprintf(
		`<svg viewBox="0 0 36 36" role="img" aria-label="Winrate %s"><circle class="track" cx="18" cy="18" r="15.5"/><circle class="fill" cx="18" cy="18" r="15.5" stroke-dasharray="%.2f 100" transform="rotate(-90 18 18)"/><text x="18" y="20.5" text-anchor="middle">%s</text></svg>`,
		template.HTMLEscapeString(fixed(f*100, 0)+"%"), f*97.4, template.HTMLEscapeString(fixed(f*100, 0)+"%")))
}

// spark desenha a linha do Leetify Rating das últimas partidas como SVG inline.
func spark(vals []float64) template.HTML {
	if len(vals) < 2 {
		return ""
	}
	lo, hi := 0.0, 0.0
	for _, v := range vals {
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	if hi-lo < 1e-9 {
		hi = lo + 1
	}
	const w, h, pad = 300.0, 120.0, 8.0
	x := func(i int) float64 { return pad + float64(i)*(w-2*pad)/float64(len(vals)-1) }
	y := func(v float64) float64 { return pad + (hi-v)/(hi-lo)*(h-2*pad) }
	var pts, dots strings.Builder
	for i, v := range vals {
		fmt.Fprintf(&pts, "%.1f,%.1f ", x(i), y(v))
		fmt.Fprintf(&dots, `<circle class="dot" cx="%.1f" cy="%.1f" r="3.5"/>`, x(i), y(v))
	}
	return template.HTML(fmt.Sprintf(
		`<svg viewBox="0 0 %.0f %.0f" role="img" aria-label="Leetify Rating nas últimas %d partidas"><line class="zero" x1="0" x2="%.0f" y1="%.1f" y2="%.1f"/><polyline class="line" points="%s"/>%s</svg>`,
		w, h, len(vals), w, y(0), y(0), strings.TrimSpace(pts.String()), dots.String()))
}

func lastAce(v *stats.View) (*stats.FeedItem, *stats.FeedPlayer) {
	for i := range v.Feed {
		for j := range v.Feed[i].Players {
			if p := v.ByID[v.Feed[i].Players[j].ID]; v.Feed[i].Players[j].Multi5k > 0 && p != nil && !p.Unranked {
				return &v.Feed[i], &v.Feed[i].Players[j]
			}
		}
	}
	return nil, nil
}

func highlights(v *stats.View, now time.Time) []highlight {
	var out []highlight
	top := func(id string) (*stats.Player, *stats.RankingEntry) {
		r := v.Ranking(id)
		if r == nil || len(r.Entries) == 0 {
			return nil, nil
		}
		return v.ByID[r.Entries[0].ID], &r.Entries[0]
	}
	if p, e := top("premier"); p != nil {
		out = append(out, highlight{Label: "Maior Premier", P: p, Value: FormatValue(e.Value, stats.UnitPremier, 0)})
	}
	if p, e := top("aim"); p != nil {
		out = append(out, highlight{Label: "Melhor mira", P: p, Value: FormatValue(e.Value, stats.UnitInt, 0), Sub: "Aim"})
	}
	var hot *stats.Player
	for _, p := range v.Ranked() {
		if p.Streak >= 3 && (hot == nil || p.Streak > hot.Streak) {
			hot = p
		}
	}
	if hot != nil {
		out = append(out, highlight{Label: "Em sequência", P: hot, Value: fmt.Sprint(hot.Streak), Sub: "vitórias seguidas"})
	}
	if p, e := top("week"); p != nil && e.Value > 0 {
		out = append(out, highlight{Label: "Mais ativo na semana", P: p, Value: fmt.Sprint(int(e.Value)), Sub: "partidas"})
	}
	if d := v.BestDuo(5); d != nil {
		out = append(out, highlight{Label: "Dupla do momento", P: v.ByID[d.A], P2: v.ByID[d.B],
			Value: pct(d.Wins, d.Matches), Sub: fmt.Sprintf("em %d partidas juntos", d.Matches)})
	}
	if it, fp := lastAce(v); fp != nil && len(out) < 6 {
		out = append(out, highlight{Label: "Último ace", P: v.ByID[fp.ID], Value: MapName(it.Map), Sub: ago(it.At, now)})
	}
	for _, id := range []string{"leetify", "hs", "positioning"} {
		if len(out) >= 6 {
			break
		}
		if p, e := top(id); p != nil {
			def := stats.RankingByID(id)
			out = append(out, highlight{Label: "Melhor " + def.Title, P: p, Value: FormatValue(e.Value, def.Unit, def.Digits)})
		}
	}
	return out
}

// withLatest devolve uma cópia da visão em que a grade de clips também tem o clip
// da semana e os últimos do Allstar. O ranking BEST deixa de fora
// e às vezes deixa de fora o que acabou de sair; sem isso o link da lista de
// últimos apontava para um clip que não estava na página.
func withLatest(v *stats.View) *stats.View {
	if v == nil || v.Week == nil {
		return v
	}
	have := map[string]bool{}
	for _, c := range v.Clips {
		have[c.ID] = true
	}
	var extra []allstar.Clip
	for _, c := range append([]allstar.Clip{v.Week.Clip}, v.Week.Latest...) {
		if c.ID == "" || c.URL == "" || have[c.ID] || v.ByID[c.SteamID] == nil {
			continue
		}
		have[c.ID] = true
		extra = append(extra, c)
	}
	if len(extra) == 0 {
		return v
	}
	cp := *v
	cp.Clips = append(slices.Clone(v.Clips), extra...)
	return &cp
}

func playerData(d pageData, p *stats.Player) pageData {
	d.P = p
	d.MineSubs = subsFor(d.Subs, p.ID)
	clips := d.V.Clips
	if p.Unranked {
		// Os clipes de quem está fora do ranking não estão em View.Clips: ficam só aqui.
		clips = p.OwnClips
	}
	for _, c := range clips {
		if c.SteamID != p.ID {
			continue
		}
		d.Mine = append(d.Mine, c)
		if len(d.Mine) == 3 {
			break
		}
	}
	if !p.Available() {
		return d
	}
	// Ranked é a mesma matilha da nota (ComputeScores), então o "melhor que a média" bate com o bônus.
	all := d.V.Ranked()
	pr := func(get func(*stats.Player) *float64) (*float64, *float64) {
		return get(p), stats.Average(all, get)
	}
	for _, b := range []struct {
		label string
		get   func(*stats.Player) *float64
	}{
		{"Aim", func(x *stats.Player) *float64 { return x.Profile.Rating.Aim }},
		{"Positioning", func(x *stats.Player) *float64 { return x.Profile.Rating.Positioning }},
		{"Utility", func(x *stats.Player) *float64 { return x.Profile.Rating.Utility }},
	} {
		v, a := pr(b.get)
		bl := barLine{Label: b.label, Value: v, Avg: a}
		bl.Diff, bl.Rank = barDelta(all, p, b.get, v, a)
		d.Bars = append(d.Bars, bl)
	}
	// A comparação com a média é a mesma que dá o bônus da Nota do Grupo (stats.CompareLines).
	var recent []statLine
	for _, c := range stats.CompareToPack(p, all) {
		sl := statLine{c.Line.Label, FormatPtr(c.Value, c.Line.Unit, c.Line.Digits), c.Cmp}
		if !c.Line.Recent {
			d.Leetify = append(d.Leetify, sl)
		} else if c.Value != nil {
			recent = append(recent, sl)
		}
	}
	tm := p.Profile.TotalMatches
	d.Leetify = append(d.Leetify, statLine{Label: "Partidas no Leetify", Value: FormatValue(tm, stats.UnitPremier, 0)})

	d.Ours = append(d.Ours, recent...)
	if len(p.Matches) > 0 {
		d.Ours = append(d.Ours,
			statLine{Label: "Aces", Value: fmt.Sprint(p.Aces)},
			statLine{Label: "4 kills num round", Value: fmt.Sprint(p.Quads)},
			statLine{Label: "Partidas na semana", Value: fmt.Sprint(p.Week)},
		)
	}
	d.Radar = radar(d.Bars)
	d.Ix = buildInsights(d, p)
	if p.Profile.Winrate != nil {
		d.Ring = ring(*p.Profile.Winrate)
	}
	d.Recent = p.Matches[:min(15, len(p.Matches))]
	d.Older = p.Matches[min(15, len(p.Matches)):]
	for _, c := range p.Profile.Ranks.Competitive {
		if c.Rank > 0 {
			d.SkillMap = append(d.SkillMap, skillMap{c.MapName, int(c.Rank)})
		}
	}
	slices.SortFunc(d.SkillMap, func(a, b skillMap) int { return cmp.Or(cmp.Compare(b.Rank, a.Rank), strings.Compare(a.Map, b.Map)) })
	return d
}

func (d pageData) ClipPeople() []clipPerson {
	if d.V == nil {
		return nil
	}
	at := map[string]int{}
	var out []clipPerson
	ids := make([]string, 0, len(d.V.Clips)+len(d.Subs))
	for _, c := range d.V.Clips {
		ids = append(ids, c.SteamID)
	}
	for _, c := range d.Subs {
		ids = append(ids, c.SteamID)
	}
	for _, id := range ids {
		if i, ok := at[id]; ok {
			out[i].N++
			continue
		}
		p := d.V.ByID[id]
		if p == nil {
			continue
		}
		at[id] = len(out)
		out = append(out, clipPerson{Player: p, N: 1})
	}
	return out
}

// HomeMax é quantos clipes do gravador da BNF a faixa dos gravados em casa mostra.
const HomeMax = 6

// HomeClips são os clipes mais novos do gravador da BNF (feitos aqui a partir da demo), para a
// faixa beta no topo da página de clipes.
func (d pageData) HomeClips() []subs.Clip {
	var out []subs.Clip
	for _, c := range d.Subs {
		if c.Auto() && c.Video() {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out[:min(len(out), HomeMax)]
}

func (d pageData) ClipKinds() []clipKind {
	if d.V == nil {
		return nil
	}
	have := map[string]int{}
	for _, c := range d.V.Clips {
		for _, tag := range strings.Fields(allstar.JoinTags(c.Title, c.Tags)) {
			have[tag]++
		}
	}
	for _, c := range d.Subs {
		for _, tag := range strings.Fields(allstar.JoinTags(c.Title, nil)) {
			have[tag]++
		}
	}
	var out []clipKind
	manual, auto := 0, 0
	for _, c := range d.Subs {
		if c.Auto() {
			auto++
		} else {
			manual++
		}
	}
	if manual > 0 && (len(d.V.Clips) > 0 || auto > 0) {
		out = append(out, clipKind{ID: "enviado", Label: "Da galera", N: manual})
	}
	if auto > 0 && (len(d.V.Clips) > 0 || manual > 0) {
		out = append(out, clipKind{ID: "bnf", Label: "Gravados pela BNF", N: auto})
	}
	for _, spec := range allstar.TagOrder {
		if have[spec.ID] > 0 {
			out = append(out, clipKind{ID: spec.ID, Label: spec.Label, N: have[spec.ID]})
		}
	}
	return out
}

// Sequências que ligam o efeito: fogo com 3 vitórias seguidas, gelo com 3 derrotas seguidas.
const (
	fxFire = 3
	fxIce  = 3
)

// fx é a classe do efeito de sequência. Vem com espaço na frente para colar no atributo class.
func fx(p *stats.Player) string {
	if p == nil {
		return ""
	}
	switch {
	case p.Streak <= -fxIce:
		return " fx-ice"
	case p.Streak >= fxFire:
		return " fx-fire"
	}
	return ""
}

// matchRow é a linha de partida do histórico, com o link de marcar ou desmarcar cheater quando a bot está ligada.
type matchRow struct {
	M      store.PlayerMatch
	Link   string
	Marked bool
	By     string
	Auto   string // o que a detecção automática pegou, quando foi ela que tirou a partida
}

func matchCtx(m store.PlayerMatch, d pageData, marked bool) matchRow {
	r := matchRow{M: m, Link: cheatLink(d, m.ID), Marked: marked}
	if marked && d.V != nil {
		if mi := d.V.Matches[m.ID]; mi != nil {
			r.By, r.Auto = mi.MarkedBy, mi.AutoText()
		}
	}
	return r
}

// cheatLink leva à Perfeitinha com o id da partida no start. O site não escreve nada:
// quem confirma e grava é a bot, e só para quem é da matilha. Sem a bot ligada, não há link.
func cheatLink(d pageData, id string) string {
	if !d.Marking || d.Bot == "" || !store.MatchIDPattern.MatchString(id) {
		return ""
	}
	// A bot só acha partida de quem está na matilha (View.Matches). Partida de convidado não tem botão.
	if d.V == nil || d.V.Matches[id] == nil {
		return ""
	}
	return "https://t.me/" + d.Bot + "?start=cheat_" + id
}

// clipForward abre a bot no privado. Ela responde com sendVideo, e encaminhar essa
// mensagem leva o player. t.me/share/url só cola um texto com link, e o Telegram
// não trata isso como vídeo.
func clipForward(bot, id string) template.URL {
	name := strings.TrimPrefix(strings.TrimSpace(bot), "@")
	key := allstar.ClipKey(id)
	if name == "" || key == "" || strings.ContainsAny(name, "/?#&") {
		return ""
	}
	return template.URL("https://t.me/" + name + "?start=c_" + key)
}

// telegramShare fica para clipe que a bot não consegue mandar como vídeo (link da galera).
// Um encode só: template.URL impede o html/template de escapar de novo o % e o +.
func telegramShare(rawURL, text string) template.URL {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return template.URL("https://t.me/share/url?url=" + url.QueryEscape(rawURL) + "&text=" + url.QueryEscape(text))
}

// proTeam junta os pros de um time, na ordem do ranking.
type proTeam struct {
	Team    string
	Rank    int
	Players []*stats.ProView
}

func proTeams(ps []*stats.ProView) []proTeam {
	var out []proTeam
	for _, p := range ps {
		if n := len(out); n > 0 && out[n-1].Team == p.Team {
			out[n-1].Players = append(out[n-1].Players, p)
			continue
		}
		out = append(out, proTeam{Team: p.Team, Rank: p.Rank, Players: []*stats.ProView{p}})
	}
	return out
}

// proDetail é a linha de detalhes do pro: estilo, HLTV 1.0 e nível da FACEIT, o que tiver.
func proDetail(p *stats.ProView) string {
	var parts []string
	switch {
	case p.AWP:
		parts = append(parts, "AWP")
	case p.SPK > 0:
		parts = append(parts, "rifle")
	}
	if p.P != nil && p.P.HLTV1 != nil {
		parts = append(parts, fmt.Sprintf("HLTV %.2f", *p.P.HLTV1))
	}
	if p.Faceit != nil {
		parts = append(parts, fmt.Sprintf("FACEIT %d", p.Faceit.Level))
	}
	return strings.Join(parts, " · ")
}

// mixKing é alguém com vitórias em mix.
type mixKing struct {
	Name string
	P    *stats.Player
	Wins int
	Elo  int
}

// mixKings ordena quem mais ganhou mix, até cinco.
// mixElo lista o Elo de mix de quem já jogou algum com placar, até dez.
func mixElo(v *stats.View, list []mix.Mix) []mixKing {
	var out []mixKing
	for key, e := range mix.Elo(list) {
		k := mixKing{Elo: int(math.Round(e))}
		if name, ok := strings.CutPrefix(key, "nome:"); ok {
			k.Name = name
		} else if p := v.ByID[key]; p != nil && !p.Unranked {
			k.Name, k.P = p.Name, p
		} else {
			continue
		}
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b mixKing) int {
		if a.Elo != b.Elo {
			return b.Elo - a.Elo
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out[:min(10, len(out))]
}

func mixKings(v *stats.View, list []mix.Mix) []mixKing {
	var out []mixKing
	for key, n := range mix.Wins(list) {
		k := mixKing{Wins: n}
		if name, ok := strings.CutPrefix(key, "nome:"); ok {
			k.Name = name
		} else if p := v.ByID[key]; p != nil && !p.Unranked {
			k.Name, k.P = p.Name, p
		} else {
			continue
		}
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b mixKing) int {
		if a.Wins != b.Wins {
			return b.Wins - a.Wins
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out[:min(5, len(out))]
}
