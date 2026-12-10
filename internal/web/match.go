package web

import (
	"cmp"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// matchSide é um time numa partida: placar visto daquele lado e quem jogou.
type matchSide struct {
	Title      string
	Outcome    string
	MyScore    int
	TheirScore int
	Rows       []matchLine
	Tot        matchTot
}

// matchTot é a soma do time, para o rodapé da tabela.
type matchTot struct {
	Show        bool
	K, D, A     int
	ADR, HS, KD string
	Rating      string
}

// matchLine é a linha de alguém na partida. Name é o nome da matilha quando a pessoa
// está no grupo; senão, o nome que veio na partida. Não usamos o nome atual da Steam.
type matchLine struct {
	P        *stats.Player
	ID       string
	Name     string
	Banned   bool
	M        store.PlayerMatch
	ADR      float64
	HS       float64
	CT       *float64
	T        *float64
	FlashFoe int
	TradeK   int
	TradeN   int
	Accuracy *float64
	Preaim   *float64
	Reaction *float64 // Time to Damage, em segundos como a API manda
	// Cheater diz que a detecção automática pegou essa pessoa; CheatPreaim e CheatTTD, em qual número.
	Cheater     bool
	CheatPreaim bool
	CheatTTD    bool
	CheatAim    string // nota de Aim do perfil, quando foi ela que pegou
	// NoPraise tira a pessoa de "Quem carregou": foi pega pela detecção ou, numa partida marcada
	// à mão, não é da matilha (a marca não diz quem era o cheater).
	NoPraise bool
}

// PreaimText é o Preaim em graus, como no resto do site. Zero é falta de dado.
func (l matchLine) PreaimText() string {
	if !valid(l.Preaim) || *l.Preaim <= 0 {
		return "—"
	}
	return FormatValue(*l.Preaim, stats.UnitDegrees, 1)
}

// TTDText é o Time to Damage em ms. A API manda segundos (reaction_time). Zero é falta de dado.
func (l matchLine) TTDText() string {
	if !valid(l.Reaction) || *l.Reaction <= 0 {
		return "—"
	}
	return FormatValue(*l.Reaction*1000, stats.UnitMs, 0)
}

// matchBar compara um número da matilha com o do outro time.
type matchBar struct {
	Label  string
	Said   string
	Ours   string
	Theirs string
	Share  int
	Lead   string
}

// matchStar é quem mais carregou aquele número em cada time.
type matchStar struct {
	Label  string
	Ours   string
	Theirs string
}

// matchOpp é um adversário, com a marca de ban quando levou depois.
type matchOpp struct {
	ID     string
	Name   string
	Banned bool
	Friend *stats.Player
}

// matchView é a página /partida/<id>.
type matchView struct {
	ID    string
	First store.PlayerMatch
	Sides []matchSide
	Opps  []matchOpp
	OT    bool
	Full  bool
	Lead  string
	Bars  []matchBar
	Stars []matchStar
	// Carry é a frase curta quando alguém fez um absurdo de abate e carregou o time.
	Carry string
	// Clip é a melhor jogada daquela partida, quando o Allstar já tem.
	Clip allstar.Clip
	// MarkedBy é quem marcou a partida como "tinha cheater" (vazio se ninguém marcou).
	MarkedBy string
	// Auto é o que a detecção automática pegou ("Preaim 3.1° de Fulano"); vazio se nada.
	Auto string
	// ClearedBy é quem liberou a partida que a detecção automática tinha tirado da conta.
	ClearedBy string
}

// buildMatch junta o que a matilha tem de uma partida. Sem ninguém, devolve nil.
// Quando a partida completa já foi lida, os dois times entram na mesma tabela.
func buildMatch(v *stats.View, id string) *matchView {
	if b, ok := v.Boards[id]; ok && len(b.Players) > 0 {
		if mv := buildMatchBoard(v, b); mv != nil {
			return withClip(v, mv)
		}
	}
	mv := &matchView{ID: id}
	sides := map[[2]int]*matchSide{}
	var opps []store.Opp
	for _, p := range append(slices.Clone(v.Players), v.Companions...) {
		for _, m := range slices.Concat(p.Matches, p.Excluded) {
			if m.ID != id {
				continue
			}
			k := [2]int{m.MyScore, m.TheirScore}
			s := sides[k]
			if s == nil {
				s = &matchSide{Outcome: m.Outcome, MyScore: m.MyScore, TheirScore: m.TheirScore}
				sides[k] = s
			}
			l := matchLine{P: p, ID: p.ID, Name: p.Name, M: m, Preaim: m.Preaim, Reaction: m.ReactionTime}
			if m.Rounds > 0 {
				l.ADR = float64(m.Damage) / float64(m.Rounds)
			}
			if m.Kills > 0 {
				l.HS = 100 * float64(m.HSKills) / float64(m.Kills)
			}
			s.Rows = append(s.Rows, l)
			if mv.First.ID == "" {
				mv.First = m
				opps = m.Opp
			}
		}
	}
	if len(sides) == 0 {
		return nil
	}
	for _, s := range sides {
		slices.SortFunc(s.Rows, func(a, b matchLine) int { return cmp.Compare(b.M.Kills, a.M.Kills) })
		mv.Sides = append(mv.Sides, *s)
	}
	slices.SortFunc(mv.Sides, func(a, b matchSide) int { return cmp.Compare(b.MyScore, a.MyScore) })
	banned := map[string]bool{}
	for _, b := range v.Banned {
		banned[b.ID] = true
	}
	for _, o := range opps {
		// Quem está fora do ranking aparece pelo nome, sem link de membro, como na tabela.
		f := v.ByID[o.ID]
		if f != nil && f.Unranked {
			f = nil
		}
		mv.Opps = append(mv.Opps, matchOpp{ID: o.ID, Name: o.Name, Banned: banned[o.ID], Friend: f})
	}
	mv.OT = mv.First.MyScore+mv.First.TheirScore > 24
	return withClip(v, mv)
}

func withClip(v *stats.View, mv *matchView) *matchView {
	if mv == nil {
		return nil
	}
	if c, ok := matchClip(v, mv.ID); ok {
		mv.Clip = c
	}
	mi := v.Matches[mv.ID]
	if mi == nil {
		return mv
	}
	if mi.Marked {
		mv.MarkedBy = cmp.Or(mi.MarkedBy, "a matilha")
	}
	mv.Auto, mv.ClearedBy = mi.AutoText(), mi.ClearedBy
	return mv
}

// markSuspects marca quem a detecção pegou (fica riscado) e quem não pode ser elogiado.
// Quem é da matilha nunca está em mi.Auto e nunca perde o elogio.
func markSuspects(v *stats.View, mv *matchView) {
	mi := v.Matches[mv.ID]
	if mi == nil {
		return
	}
	for i := range mv.Sides {
		for j := range mv.Sides[i].Rows {
			r := &mv.Sides[i].Rows[j]
			if s, ok := mi.Suspect(r.ID); ok {
				r.Cheater, r.CheatPreaim, r.CheatTTD, r.CheatAim = true, s.Preaim != nil, s.Reaction != nil, s.AimText()
			}
			r.NoPraise = r.Cheater || (mi.Marked && (r.P == nil || r.P.Guest))
		}
	}
}

// praised são as linhas que podem aparecer em "Quem carregou".
func praised(rows []matchLine) []matchLine {
	return slices.DeleteFunc(slices.Clone(rows), func(l matchLine) bool { return l.NoPraise })
}

// buildMatchBoard monta os dois times. O nome da matilha vence o nome da partida,
// que costuma ser o da Steam.
func buildMatchBoard(v *stats.View, b store.MatchBoard) *matchView {
	if len(b.Players) == 0 {
		return nil
	}
	banned := map[string]bool{}
	for _, ban := range v.Banned {
		banned[ban.ID] = true
	}
	scoreOf := map[int]int{}
	for _, s := range b.Scores {
		scoreOf[s.Team] = s.Score
	}
	sides := map[int]*matchSide{}
	var order []int
	for _, pl := range b.Players {
		s := sides[pl.Team]
		if s == nil {
			s = &matchSide{MyScore: scoreOf[pl.Team]}
			sides[pl.Team] = s
			order = append(order, pl.Team)
		}
		known := v.ByID[pl.ID]
		name := pl.Name
		if known != nil && known.Name != "" {
			name = known.Name
		}
		l := matchLine{P: known, ID: pl.ID, Name: name, Banned: banned[pl.ID] && known == nil,
			CT: pl.CTRating, T: pl.TRating, FlashFoe: pl.FlashFoe, TradeK: pl.TradeKills, TradeN: pl.TradeOpp,
			Accuracy: pl.Accuracy, Preaim: pl.Preaim, Reaction: pl.Reaction,
			M: store.PlayerMatch{
				Kills: pl.Kills, Deaths: pl.Deaths, Assists: pl.Assists, HSKills: pl.HSKills,
				Rounds: pl.Rounds, Damage: pl.Damage, Multi3k: pl.Multi3k, Multi4k: pl.Multi4k, Multi5k: pl.Multi5k,
				Rating: pl.Rating,
			}}
		if pl.Rounds > 0 {
			l.ADR = float64(pl.Damage) / float64(pl.Rounds)
		}
		if pl.Kills > 0 {
			l.HS = 100 * float64(pl.HSKills) / float64(pl.Kills)
		}
		s.Rows = append(s.Rows, l)
	}
	mv := &matchView{ID: b.ID, Full: true, OT: false}
	for _, team := range order {
		s := sides[team]
		other := 0
		for t, sc := range scoreOf {
			if t != team {
				other = sc
			}
		}
		s.TheirScore = other
		switch {
		case s.MyScore > s.TheirScore:
			s.Outcome = "win"
		case s.MyScore < s.TheirScore:
			s.Outcome = "loss"
		default:
			s.Outcome = "tie"
		}
		slices.SortFunc(s.Rows, func(a, b matchLine) int { return cmp.Compare(b.M.Kills, a.M.Kills) })
		mv.Sides = append(mv.Sides, *s)
	}
	ours := 0
	best := -1
	for i, s := range mv.Sides {
		n := 0
		for _, row := range s.Rows {
			if row.P != nil && !row.P.Guest {
				n++
			}
		}
		if n > best {
			best, ours = n, i
		}
	}
	if ours > 0 {
		mv.Sides[0], mv.Sides[ours] = mv.Sides[ours], mv.Sides[0]
	}
	if len(mv.Sides) > 0 {
		mv.Sides[0].Title = "A matilha"
	}
	if len(mv.Sides) > 1 {
		mv.Sides[1].Title = "Do outro lado"
	}
	first := mv.Sides[0]
	mv.First = store.PlayerMatch{ID: b.ID, Map: b.Map, DataSource: b.DataSource, FinishedAt: b.FinishedAt,
		Outcome: first.Outcome, MyScore: first.MyScore, TheirScore: first.TheirScore}
	mv.OT = first.MyScore+first.TheirScore > 24
	markSuspects(v, mv)
	if len(mv.Sides) == 2 {
		compareSides(mv)
	}
	return mv
}

// compareSides monta o lado a lado e quem carregou cada número. Só com os dois times.
func compareSides(mv *matchView) {
	a, b := roll(mv.Sides[0].Rows), roll(mv.Sides[1].Rows)
	mv.Sides[0].Tot, mv.Sides[1].Tot = a.tot(), b.tot()
	add := func(label, said string, ours, theirs float64, ok bool, higher bool, eps float64, oursText, theirsText string) {
		if !ok || (ours == 0 && theirs == 0) {
			return
		}
		mv.Bars = append(mv.Bars, matchBar{
			Label: label, Said: said, Ours: oursText, Theirs: theirsText,
			Share: shareOf(ours, theirs, higher), Lead: whoLead(ours, theirs, eps, higher),
		})
	}
	add("Abates", "abates", float64(a.k), float64(b.k), true, true, 0, fmt.Sprint(a.k), fmt.Sprint(b.k))
	add("Mortes", "menos mortes", float64(a.d), float64(b.d), true, false, 0, fmt.Sprint(a.d), fmt.Sprint(b.d))
	add("Assistências", "assistências", float64(a.a), float64(b.a), true, true, 0, fmt.Sprint(a.a), fmt.Sprint(b.a))
	akd, aok := a.kd()
	bkd, bok := b.kd()
	add("K/D", "K/D", akd, bkd, aok && bok, true, 0.01, fixed(akd, 2), fixed(bkd, 2))
	aadr, aok := a.adr.mean()
	badr, bok := b.adr.mean()
	add("ADR", "ADR", aadr, badr, aok && bok, true, 0.5, fmt.Sprintf("%.0f", aadr), fmt.Sprintf("%.0f", badr))
	ahs, aok := a.hsPct()
	bhs, bok := b.hsPct()
	add("HS%", "HS%", ahs, bhs, aok && bok, true, 0.5, fmt.Sprintf("%.0f%%", ahs), fmt.Sprintf("%.0f%%", bhs))
	ar, aok := a.rating.mean()
	br, bok := b.rating.mean()
	add("Rating", "rating", ar, br, aok && bok, true, 0.005, FormatValue(ar, stats.UnitSigned, 2), FormatValue(br, stats.UnitSigned, 2))
	act, aok := a.ct.mean()
	bct, bok := b.ct.mean()
	add("Rating no CT", "rating no CT", act, bct, aok && bok, true, 0.005, FormatValue(act, stats.UnitSigned, 2), FormatValue(bct, stats.UnitSigned, 2))
	at, aok := a.t.mean()
	bt, bok := b.t.mean()
	add("Rating no T", "rating no T", at, bt, aok && bok, true, 0.005, FormatValue(at, stats.UnitSigned, 2), FormatValue(bt, stats.UnitSigned, 2))
	atr, aok := a.trades()
	btr, bok := b.trades()
	add("Trades", "trades", atr, btr, aok && bok, true, 0.5, a.tradeText(), b.tradeText())
	add("Flash no inimigo", "flash no inimigo", float64(a.flash), float64(b.flash), a.flash+b.flash > 0, true, 0, fmt.Sprint(a.flash), fmt.Sprint(b.flash))
	aacc, aok := a.acc.mean()
	bacc, bok := b.acc.mean()
	add("Accuracy (Enemy Spotted)", "Accuracy (Enemy Spotted)", aacc, bacc, aok && bok, true, 0.005, fmt.Sprintf("%.0f%%", aacc*100), fmt.Sprintf("%.0f%%", bacc*100))
	ap, aok := a.preaim.mean()
	bp, bok := b.preaim.mean()
	add("Preaim", "Preaim", ap, bp, aok && bok, false, 0.05, fmt.Sprintf("%.1f°", ap), fmt.Sprintf("%.1f°", bp))
	art, aok := a.react.mean()
	brt, bok := b.react.mean()
	add("Time to Damage", "Time to Damage", art, brt, aok && bok, false, 0.005, fmt.Sprintf("%.0f ms", art*1000), fmt.Sprintf("%.0f ms", brt*1000))
	mv.Lead = matchLead(mv.Bars)
	// Cheater não é elogiado: vale o próximo melhor do time. Sem ninguém dos dois lados, o número sai.
	star := func(label string, score func(matchLine) (float64, bool), text func(matchLine) string) {
		has := func(l matchLine) bool { _, ok := score(l); return ok }
		if !slices.ContainsFunc(mv.Sides[0].Rows, has) || !slices.ContainsFunc(mv.Sides[1].Rows, has) {
			return
		}
		ours, okA := bestLine(praised(mv.Sides[0].Rows), score, text)
		theirs, okB := bestLine(praised(mv.Sides[1].Rows), score, text)
		if !okA && !okB {
			return
		}
		mv.Stars = append(mv.Stars, matchStar{Label: label, Ours: cmp.Or(ours, "—"), Theirs: cmp.Or(theirs, "—")})
	}
	star("Rating", func(l matchLine) (float64, bool) {
		if l.M.Rating == nil {
			return 0, false
		}
		return *l.M.Rating, true
	}, func(l matchLine) string { return l.Name + " · " + FormatPtr(l.M.Rating, stats.UnitSigned, 2) })
	star("Abates", func(l matchLine) (float64, bool) { return float64(l.M.Kills), l.M.Kills > 0 }, func(l matchLine) string {
		return fmt.Sprintf("%s · %d", l.Name, l.M.Kills)
	})
	star("ADR", func(l matchLine) (float64, bool) { return l.ADR, l.M.Rounds > 0 }, func(l matchLine) string {
		return fmt.Sprintf("%s · %.0f", l.Name, l.ADR)
	})
	star("Assistências", func(l matchLine) (float64, bool) { return float64(l.M.Assists), l.M.Assists > 0 }, func(l matchLine) string {
		return fmt.Sprintf("%s · %d", l.Name, l.M.Assists)
	})
	var notes []string
	for _, side := range mv.Sides {
		if line, ok := absurdCarry(praised(side.Rows)); ok {
			notes = append(notes, line)
		}
	}
	mv.Carry = strings.Join(notes, " ")
}

// absurdCarry marca quem fez abate demais e ficou bem na frente do próprio time.
// 25 já é muito. Oito a mais que o próximo é carregada, não só um jogo bom.
func absurdCarry(rows []matchLine) (string, bool) {
	if len(rows) == 0 {
		return "", false
	}
	top := rows[0]
	second := -1
	for _, row := range rows[1:] {
		if row.M.Kills > top.M.Kills {
			second = top.M.Kills
			top = row
		} else if row.M.Kills > second {
			second = row.M.Kills
		}
	}
	if second < 0 {
		second = 0
	}
	if top.M.Kills < 25 || top.M.Kills <= top.M.Deaths || top.M.Kills < second+8 {
		return "", false
	}
	return top.Name + " fez " + fmt.Sprint(top.M.Kills) + ". Nem Noé.", true
}

type meanAcc struct {
	sum float64
	n   int
}

func (a *meanAcc) add(v *float64) {
	if v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) {
		a.sum += *v
		a.n++
	}
}

func (a meanAcc) mean() (float64, bool) {
	if a.n == 0 {
		return 0, false
	}
	return a.sum / float64(a.n), true
}

type rolled struct {
	k, d, a, head, flash int
	tradeK, tradeN       int
	adr, rating          meanAcc
	ct, t, acc           meanAcc
	preaim, react        meanAcc
}

func roll(rows []matchLine) rolled {
	var r rolled
	for _, row := range rows {
		r.k += row.M.Kills
		r.d += row.M.Deaths
		r.a += row.M.Assists
		r.head += row.M.HSKills
		r.flash += row.FlashFoe
		r.tradeK += row.TradeK
		r.tradeN += row.TradeN
		if row.M.Rounds > 0 {
			adr := row.ADR
			r.adr.add(&adr)
		}
		r.rating.add(row.M.Rating)
		r.ct.add(row.CT)
		r.t.add(row.T)
		r.acc.add(row.Accuracy)
		r.preaim.add(row.Preaim)
		r.react.add(row.Reaction)
	}
	return r
}

func (r rolled) kd() (float64, bool) {
	if r.k == 0 && r.d == 0 {
		return 0, false
	}
	if r.d == 0 {
		return float64(r.k), true
	}
	return float64(r.k) / float64(r.d), true
}

func (r rolled) hsPct() (float64, bool) {
	if r.k == 0 {
		return 0, false
	}
	return 100 * float64(r.head) / float64(r.k), true
}

func (r rolled) trades() (float64, bool) {
	if r.tradeN == 0 {
		return 0, false
	}
	return 100 * float64(r.tradeK) / float64(r.tradeN), true
}

func (r rolled) tradeText() string {
	return fmt.Sprintf("%d/%d", r.tradeK, r.tradeN)
}

func (r rolled) tot() matchTot {
	t := matchTot{Show: true, K: r.k, D: r.d, A: r.a, KD: matchKD(r.k, r.d), Rating: "—"}
	if v, ok := r.adr.mean(); ok {
		t.ADR = fmt.Sprintf("%.0f", v)
	}
	if v, ok := r.hsPct(); ok {
		t.HS = fmt.Sprintf("%.0f%%", v)
	}
	if v, ok := r.rating.mean(); ok {
		t.Rating = FormatValue(v, stats.UnitSigned, 2)
	}
	return t
}

func matchKD(k, d int) string {
	if d == 0 {
		return fmt.Sprint(k)
	}
	return fixed(float64(k)/float64(d), 2)
}

func shareOf(ours, theirs float64, higher bool) int {
	left, right := ours, theirs
	if !higher {
		left, right = -ours, -theirs
	}
	den := math.Abs(left) + math.Abs(right)
	if den < 1e-9 {
		return 50
	}
	pct := 50 + 42*(left-right)/den
	return int(math.Round(math.Max(8, math.Min(92, pct))))
}

func whoLead(ours, theirs, eps float64, higher bool) string {
	d := ours - theirs
	if !higher {
		d = -d
	}
	switch {
	case d > eps:
		return "ours"
	case d < -eps:
		return "theirs"
	default:
		return "tie"
	}
}

func matchLead(bars []matchBar) string {
	var ours, theirs []string
	for _, b := range bars {
		switch b.Lead {
		case "ours":
			ours = append(ours, b.Said)
		case "theirs":
			theirs = append(theirs, b.Said)
		}
	}
	// Só as três primeiras de cada lado: a tabela já mostra o resto.
	top := func(xs []string) string { return joinPT(xs[:min(3, len(xs))]) }
	var parts []string
	switch total := len(ours) + len(theirs); {
	case len(ours) > 0 && len(theirs) == 0:
		parts = append(parts, "A matilha foi melhor em tudo, de "+top(ours)+" pra baixo.")
	case len(ours) > 0:
		parts = append(parts, fmt.Sprintf("A matilha foi melhor em %d de %d números, como %s.", len(ours), total, top(ours)))
	}
	if len(theirs) > 0 {
		parts = append(parts, "O outro lado levou "+top(theirs)+".")
	}
	return strings.Join(parts, " ")
}

func joinPT(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	case 2:
		return xs[0] + " e " + xs[1]
	default:
		return strings.Join(xs[:len(xs)-1], ", ") + " e " + xs[len(xs)-1]
	}
}

func bestLine(rows []matchLine, score func(matchLine) (float64, bool), text func(matchLine) string) (string, bool) {
	ok := false
	var best matchLine
	var bestV float64
	for _, row := range rows {
		v, yes := score(row)
		if !yes || (ok && v <= bestV) {
			continue
		}
		ok, best, bestV = true, row, v
	}
	if !ok {
		return "", false
	}
	return text(best), true
}

// weekClips escolhe os melhores clips dos últimos 7 dias: o clip da semana na frente,
// depois os outros pela nota da jogada. Se a semana tiver menos de n, completa com os
// mais recentes.
// matchClip escolhe a mesma jogada que o aviso da partida: a de maior Play,
// já marcada com o id, ou a do horário do Allstar.
func matchClip(v *stats.View, id string) (allstar.Clip, bool) {
	if v == nil || id == "" {
		return allstar.Clip{}, false
	}
	var it stats.FeedItem
	for _, f := range v.Feed {
		if f.MatchID == id {
			it = f
			break
		}
	}
	var best *allstar.Clip
	melhor := func(c allstar.Clip) {
		if !clipPlayable(c.URL) {
			return
		}
		if best == nil || c.Play > best.Play || (c.Play == best.Play && c.CreatedAt.Before(best.CreatedAt)) ||
			(c.Play == best.Play && c.CreatedAt.Equal(best.CreatedAt) && c.ID < best.ID) {
			cp := c
			best = &cp
		}
	}
	for _, c := range clipsOf(v) {
		if c.Match == id {
			melhor(c)
			continue
		}
		if it.MatchID == "" || c.Match != "" || !playerIn(it, c.SteamID) || !clipOnTime(v, it, c) {
			continue
		}
		melhor(c)
	}
	if best == nil {
		return allstar.Clip{}, false
	}
	return *best, true
}

func clipsOf(v *stats.View) []allstar.Clip {
	if v == nil {
		return nil
	}
	out := make([]allstar.Clip, 0, len(v.Clips)+8)
	seen := map[string]bool{}
	add := func(c allstar.Clip) {
		if c.ID == "" || c.URL == "" || seen[c.ID] {
			return
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	for _, c := range v.Clips {
		add(c)
	}
	if v.Week != nil {
		add(v.Week.Clip)
		for _, c := range v.Week.Latest {
			add(c)
		}
	}
	return out
}

func playerIn(it stats.FeedItem, id string) bool {
	for _, p := range it.Players {
		if p.ID == id {
			return true
		}
	}
	return false
}

func clipOnTime(v *stats.View, it stats.FeedItem, c allstar.Clip) bool {
	if it.At.IsZero() || !allstar.Fits(c, it.Map, it.At, it.MyScore+it.TheirScore) {
		return false
	}
	if !c.PlayedAt.IsZero() {
		d := c.PlayedAt.Sub(it.At)
		if d < 0 {
			d = -d
		}
		if d <= 3*time.Minute {
			return true
		}
		// O Allstar manda a hora da jogada bem depois do fim que o Leetify grava.
		// Aí vale a hora em que o clipe foi criado, e a partida mais recente da pessoa.
	}
	if c.CreatedAt.IsZero() {
		return false
	}
	espera := c.CreatedAt.Sub(it.At)
	if espera < 0 || espera > 8*time.Hour {
		return false
	}
	var quando time.Time
	id := ""
	for _, o := range v.Feed {
		if !playerIn(o, c.SteamID) || o.At.After(c.CreatedAt) {
			continue
		}
		if id == "" || o.At.After(quando) {
			quando, id = o.At, o.MatchID
		}
	}
	return id == it.MatchID
}

func clipPlayable(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "allstar.gg" || strings.HasSuffix(h, ".allstar.gg")
}

func weekClips(v *stats.View, now time.Time, n int) []allstar.Clip {
	var week, rest []allstar.Clip
	for _, c := range v.Clips {
		if !c.CreatedAt.IsZero() && now.Sub(c.CreatedAt) <= 7*24*time.Hour {
			week = append(week, c)
		} else {
			rest = append(rest, c)
		}
	}
	featured := ""
	if v.Week != nil {
		featured = v.Week.Clip.ID
	}
	slices.SortStableFunc(week, func(a, b allstar.Clip) int {
		if (a.ID == featured) != (b.ID == featured) {
			if a.ID == featured {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Play, a.Play)
	})
	slices.SortStableFunc(rest, func(a, b allstar.Clip) int { return b.CreatedAt.Compare(a.CreatedAt) })
	out := append(week, rest...)
	return out[:min(n, len(out))]
}
