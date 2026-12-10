package stats

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/faceit"
	"github.com/Zuzawerewolf/BNF/internal/friends"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/steam"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

type Player struct {
	ID         string
	Name       string
	Persona    string
	Avatar     string
	AvatarFull string
	LeetifyURL string
	SteamURL   string
	Telegram   string
	Status     leetify.Status
	Position   int
	Profile    *leetify.Profile
	Matches    []store.PlayerMatch
	// Excluded são as partidas com cheater: marcadas pela matilha ou pegas pela detecção automática.
	// Ficam fora de Matches, do Profile.RecentMatches e de toda conta nossa; a página do jogador só lista.
	Excluded []store.PlayerMatch
	// PremierGains são os pontos de Premier ganhos em cada partida, calculados sobre o RecentMatches
	// sem filtro: a partida com cheater que fica no meio não pode pesar no ganho da seguinte.
	PremierGains map[string]float64
	Score        *Score
	FetchedAt    time.Time

	// Números nossos, calculados das partidas do /matches.
	KD        *float64
	Form      []string // últimas 10, da mais antiga para a mais nova
	Streak    int      // >0 vitórias seguidas, <0 derrotas seguidas
	Aces      int
	Quads     int
	Week      int
	BestMatch *store.PlayerMatch
	Maps      []PlayerMap
	Mates     []MateStat
	Spark     []float64
	Columns   []Column
	Insights  *Insights // séries e agrupamentos por partida, para os gráficos do perfil
	HistFrom  time.Time
	HistTo    time.Time

	// Guest veio das partidas do Zuza e não entra na Nota do Grupo.
	Guest    bool
	Together int
	// Unranked é quem está com "fora_do_ranking" no friends.json: tem perfil e nota própria
	// (ScoreOutside, para o perfil e o mix), mas fica sem posição e fora dos ranks, dos pódios,
	// dos destaques, dos fatos e da média da matilha.
	Unranked bool
	// OwnClips são os clipes do Allstar de quem está fora do ranking. Eles não entram em
	// View.Clips nem em View.Week: aparecem só no perfil da pessoa (unrankedClips).
	OwnClips []allstar.Clip
	// SteamCS são horas e carreira vindas da Steam; nil se o perfil não mostra.
	SteamCS *steam.CS2
	// Playing diz que a pessoa está com o CS2 aberto agora, pela Steam.
	Playing bool
	// Lobby é o lobby aberto da pessoa na Steam, quando ela deixa amigos entrarem.
	Lobby string
	// Since é quando a conta da Steam foi criada.
	Since time.Time
	// Games é o que a pessoa jogou nas últimas duas semanas, qualquer jogo.
	Games []steam.Game
	// Inv é o resumo do inventário público de CS2.
	Inv *steam.Inventory
	// Weeks são as horas de CS2 por semana; Hours7 é o total dos últimos 7 dias.
	Weeks  []WeekHours
	Hours7 *float64
	// HLTV1 e ADR são contas nossas nas partidas recentes.
	HLTV1 *float64
	ADR   *float64
	// LikePro é o pro brasileiro de estilo mais parecido; AWPStyle diz que o estilo é de AWP.
	LikePro  *ProLike
	AWPStyle bool
	// ProLikes são os três pros de estilo mais parecido; NearPro é o pro com nota logo
	// acima; AbovePros diz que a nota passa a de todos os pros da lista.
	ProLikes  []ProLike
	NearPro   *ProLike
	AbovePros bool
	// Faceit é o CS2 da pessoa na FACEIT, quando tem conta e o dado ainda vale.
	Faceit *faceit.Player
}

// SteamHas diz se tem número de carreira da Steam.
func (p *Player) SteamHas() bool { return p.SteamCS != nil && p.SteamCS.HasStats }

// Column é uma partida recente desenhada como barra. H já vem em porcentagem.
type Column struct {
	Outcome string
	H       string
}

func (p *Player) Available() bool { return p.Status == leetify.StatusOK && p.Profile != nil }

func (p *Player) ScoreValue() *float64 {
	if p.Score == nil {
		return nil
	}
	return p.Score.Value
}

type PlayerMap struct {
	Map     string
	Matches int
	Wins    int
	Rating  *float64 // média de leetify_rating das partidas (nossa)
}

type MateStat struct {
	ID        string
	Matches   int
	Wins      int
	WinsKnown bool
}

type FeedPlayer struct {
	ID      string
	Kills   int
	Deaths  int
	Rating  *float64
	Multi5k int
	Multi4k int
}

type FeedItem struct {
	MatchID    string
	At         time.Time
	Map        string
	DataSource string
	Outcome    string
	MyScore    int
	TheirScore int
	Players    []FeedPlayer
}

type Duo struct {
	A, B    string
	Matches int
	Wins    int
}

type GroupMap struct {
	Map        string
	Matches    int
	Wins       int
	Best       string // id do jogador com maior média de rating no mapa (mín. 5 partidas)
	BestRating float64
}

// MatchInfo descreve uma partida do histórico de quem está na matilha, marcada ou não.
// Serve para o botão de marcar e para a bot achar a partida pelo id.
type MatchInfo struct {
	ID         string
	At         time.Time
	Map        string
	DataSource string
	MyScore    int
	TheirScore int
	Players    []string // ids de quem da matilha jogou
	// Marked é a marca manual de "tinha cheater", com quem marcou.
	Marked   bool
	MarkedBy string
	MarkedAt time.Time
	// Auto são os suspeitos da detecção automática (cheater.go). Vazio se a matilha liberou.
	Auto []Suspect
	// ClearedBy é quem da matilha liberou a partida que a detecção automática tinha tirado.
	ClearedBy string
}

type View struct {
	Matches    map[string]*MatchInfo
	UpdatedAt  time.Time
	OldestData time.Time
	Players    []*Player
	ByID       map[string]*Player
	Rankings   []Ranking
	Feed       []FeedItem
	// OutFeed são as partidas da matilha que ficaram fora da conta por cheater, no formato do Feed.
	// Servem só para a bot avisar a partida dizendo que teve cheater.
	OutFeed    []FeedItem
	Duos       []Duo
	Maps       []GroupMap
	Companions []*Player
	Clips      []allstar.Clip
	Week       *allstar.Week
	// Pros são os pros brasileiros com nota pela mesma régua da matilha.
	Pros []*ProView
	// Banned são adversários que levaram ban depois de jogar contra a matilha.
	Banned []BannedOpp
	// Boards são as partidas com os dois times.
	Boards map[string]store.MatchBoard
	// NewRating4 são as conquistas do bônus permanente vistas agora e que ainda não estavam
	// gravadas (Snapshot.Rating4). Quem publica grava em DATA_DIR/rating4.json.
	NewRating4 map[string]store.Rating4
}

func (v *View) Available() []*Player {
	out := make([]*Player, 0, len(v.Players))
	for _, p := range v.Players {
		if p.Available() {
			out = append(out, p)
		}
	}
	return out
}

// Ranked é quem entra nas contas da matilha: Nota do Grupo, ranks, pódios, destaques, fatos e
// a média do "melhor que a média". É Available sem quem está fora do ranking (Unranked).
func (v *View) Ranked() []*Player {
	out := make([]*Player, 0, len(v.Players))
	for _, p := range v.Players {
		if p.Available() && !p.Unranked {
			out = append(out, p)
		}
	}
	return out
}

func (v *View) Ranking(id string) *Ranking {
	for i := range v.Rankings {
		if v.Rankings[i].Def.ID == id {
			return &v.Rankings[i]
		}
	}
	return nil
}

// FindPlayer procura por nome do grupo, nome da Steam ou steam64, sem diferenciar maiúsculas.
func (v *View) FindPlayer(q string) *Player {
	q = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(q, "@")))
	if q == "" {
		return nil
	}
	if p := v.ByID[q]; p != nil {
		return p
	}
	var prefix *Player
	for _, list := range [][]*Player{v.Players, v.Companions} {
		for _, p := range list {
			n, s := strings.ToLower(p.Name), strings.ToLower(p.Persona)
			if n == q || s == q {
				return p
			}
			if prefix == nil && (strings.HasPrefix(n, q) || strings.Contains(s, q)) {
				prefix = p
			}
		}
	}
	return prefix
}

func Build(s *store.Snapshot, now time.Time) *View {
	v := &View{UpdatedAt: s.UpdatedAt, ByID: map[string]*Player{}, Matches: map[string]*MatchInfo{}}
	// scored é a entrada da Nota do Grupo: só quem é da matilha, já com Profile e Matches sem cheater.
	var scored []*Player
	// outside é quem está fora do ranking: nota à parte, fora da média (ScoreOutside).
	var outside []*Player
	cheats := cheatersOf(s)
	add := func(f friends.Friend, guest bool) *Player {
		e := s.Entries[f.Steam64ID]
		p := &Player{
			ID:         f.Steam64ID,
			Name:       f.Nome,
			LeetifyURL: "https://leetify.com/app/profile/" + f.Steam64ID,
			SteamURL:   "https://steamcommunity.com/profiles/" + f.Steam64ID,
			Telegram:   f.Telegram,
			Status:     leetify.StatusError,
			Guest:      guest,
			Unranked:   f.ForaDoRanking && !guest,
			Together:   f.Partidas,
		}
		if f.SteamURL != "" {
			p.SteamURL = f.SteamURL
		}
		if c, okc := s.SteamStats[f.Steam64ID]; okc && (c.HasTime || c.HasStats) {
			p.SteamCS = &c
		}
		if fp, okf := s.Faceit[f.Steam64ID]; okf && fp.ID != "" && fp.Fresh(now) {
			p.Faceit = &fp
		}
		if g := s.Games[f.Steam64ID]; len(g) > 0 {
			p.Games = g
		}
		if inv, oki := s.Inventory[f.Steam64ID]; oki && !inv.Private {
			p.Inv = &inv
		}
		p.Weeks, p.Hours7 = weekHours(s.Playtime[f.Steam64ID], now)
		if sp, okp := s.Steam[f.Steam64ID]; okp {
			p.Playing, p.Lobby = sp.PlayingCS(), sp.LobbySteamID
			if sp.TimeCreated > 0 {
				p.Since = time.Unix(sp.TimeCreated, 0).UTC()
			}
			p.Persona, p.AvatarFull = sp.PersonaName, sp.AvatarFull
			p.Avatar = sp.AvatarFull
			if p.Avatar == "" {
				p.Avatar = sp.AvatarMedium
			}
		}
		if e != nil {
			p.Status, p.FetchedAt = e.Status, e.FetchedAt
			if e.Status == leetify.StatusOK && e.Profile != nil {
				p.PremierGains = PremierGains(e.Profile)
				p.Profile, p.Matches, p.Excluded = withoutCheaters(v, p.ID, e, cheats, guest)
				if !guest && !p.Unranked {
					scored = append(scored, p)
				} else if p.Unranked {
					outside = append(outside, p)
				}
				if v.OldestData.IsZero() || e.FetchedAt.Before(v.OldestData) {
					v.OldestData = e.FetchedAt
				}
			}
		}
		derive(p, now)
		v.ByID[p.ID] = p
		return p
	}
	for _, f := range s.Friends {
		v.Players = append(v.Players, add(f, false))
	}
	for _, f := range s.Companions {
		if v.ByID[f.Steam64ID] != nil {
			continue
		}
		v.Companions = append(v.Companions, add(f, true))
	}
	for id, sc := range ComputeScores(scored) {
		v.ByID[id].Score = sc
	}
	// Quem está fora do ranking ganha a nota à parte, contra a mesma matilha, só para o perfil e o mix.
	for id, sc := range ScoreOutside(outside, scored) {
		v.ByID[id].Score = sc
	}
	for _, p := range v.Players {
		p.HLTV1, p.ADR = hltv1(p.Matches)
	}
	for _, p := range v.Companions {
		p.HLTV1, p.ADR = hltv1(p.Matches)
	}
	v.Rankings = append(BuildRankings(v.Ranked()), BuildSteamRankings(v.Players)...)
	useFaceitAPI(v)
	// BNF 1.2: bônus permanente, bônus de TOP 5 e punição, com os rankings já como /ranks mostra.
	applyNota12(v, s, now)
	if r := v.Ranking("nota"); r != nil {
		for i, e := range r.Entries {
			v.ByID[e.ID].Position = i + 1
		}
	}
	sort.SliceStable(v.Players, func(i, j int) bool {
		a, b := v.Players[i], v.Players[j]
		pa, pb := a.Position, b.Position
		if pa == 0 {
			pa = math.MaxInt
		}
		if pb == 0 {
			pb = math.MaxInt
		}
		if pa != pb {
			return pa < pb
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	// Feed, OutFeed, duplas e mapas são da matilha ranqueada: quem está fora do ranking não entra
	// (rankedMatches), e a partida só dele some. Ele continua no próprio perfil e na página da partida.
	v.Feed = buildFeed(v, rankedMatches(func(p *Player) []store.PlayerMatch { return p.Matches }))
	v.OutFeed = buildFeed(v, rankedMatches(func(p *Player) []store.PlayerMatch { return p.Excluded }))
	v.Pros = buildPros(v, s, now)
	v.Banned = buildBannedOpps(v, s)
	v.Boards = s.Boards
	// As duplas saem do feed com todo mundo, para o perfil de quem está fora do ranking ainda
	// mostrar com quem joga; v.Duos e o "Com quem joga" dos outros ficam sem ele (buildMates).
	duos := buildDuos(buildFeed(v, func(p *Player) []store.PlayerMatch { return p.Matches }))
	v.Duos = slices.DeleteFunc(slices.Clone(duos), func(d Duo) bool { return v.ByID[d.A].Unranked || v.ByID[d.B].Unranked })
	buildMates(v, duos)
	v.Maps = buildGroupMaps(v)
	// Clipes: só de quem é da matilha e está no ranking. Os de quem está fora dele ficam no perfil.
	allow := map[string]struct{}{}
	for _, f := range s.Friends {
		if p := v.ByID[f.Steam64ID]; p != nil && !p.Unranked {
			allow[f.Steam64ID] = struct{}{}
		}
	}
	v.Clips = allstar.Select(s.Clips, allow)
	v.Week = rankedWeek(s.Week, s.Clips, allow)
	unrankedClips(v, s)
	return v
}

// rankedWeek é o clip da semana sem quem está fora do ranking: os últimos dele saem da lista e,
// se o clip da semana é dele, vale o melhor dos outros na mesma janela (allstar.PickWeek). Sem
// nenhum, não há clip da semana.
func rankedWeek(w *allstar.Week, clips []allstar.Clip, allow map[string]struct{}) *allstar.Week {
	if w == nil {
		return nil
	}
	in := func(c allstar.Clip) bool { _, ok := allow[c.SteamID]; return ok }
	cp := *w
	cp.Latest = slices.DeleteFunc(slices.Clone(w.Latest), func(c allstar.Clip) bool { return !in(c) })
	if !in(w.Clip) || w.Clip.URL == "" {
		var pool []allstar.Clip
		for _, c := range append(slices.Clone(clips), w.Latest...) {
			if in(c) {
				pool = append(pool, c)
			}
		}
		best := allstar.PickWeek(pool, w.From, w.To)
		if best == nil {
			return nil
		}
		cp.Clip = *best
	}
	return &cp
}

// unrankedClips guarda em Player.OwnClips os clipes de quem está fora do ranking, para o perfil.
func unrankedClips(v *View, s *store.Snapshot) {
	all := slices.Clone(s.Clips)
	if s.Week != nil {
		all = append(append(all, s.Week.Clip), s.Week.Latest...)
	}
	for _, p := range v.Players {
		if !p.Unranked {
			continue
		}
		p.OwnClips = allstar.Select(all, map[string]struct{}{p.ID: {}})
	}
}

// withoutCheaters separa as partidas com cheater das demais e devolve o perfil sem elas em RecentMatches.
// O perfil do snapshot é compartilhado e não pode ser alterado, então a troca é feita numa cópia.
// As métricas agregadas do Leetify (Rating, Premier, Aim...) vêm prontas da API e não mudam.
func withoutCheaters(v *View, id string, e *store.Entry, c cheaters, guest bool) (*leetify.Profile, []store.PlayerMatch, []store.PlayerMatch) {
	var kept, out []store.PlayerMatch
	for _, m := range e.Matches {
		noteMatch(v, id, m, c, guest)
		if c.out(m.ID) {
			out = append(out, m)
			continue
		}
		kept = append(kept, m)
	}
	prof := e.Profile
	for _, r := range e.Profile.RecentMatches {
		if c.out(r.ID) {
			cp := *e.Profile
			cp.RecentMatches = make([]leetify.RecentMatch, 0, len(e.Profile.RecentMatches))
			for _, r := range e.Profile.RecentMatches {
				if !c.out(r.ID) {
					cp.RecentMatches = append(cp.RecentMatches, r)
				}
			}
			prof = &cp
			break
		}
	}
	return prof, kept, out
}

func noteMatch(v *View, id string, m store.PlayerMatch, c cheaters, guest bool) {
	if guest {
		return
	}
	mi := v.Matches[m.ID]
	if mi == nil {
		mi = &MatchInfo{ID: m.ID, At: m.FinishedAt, Map: m.Map, DataSource: m.DataSource, MyScore: m.MyScore, TheirScore: m.TheirScore,
			Auto: c.auto[m.ID]}
		if mk, ok := c.marks[m.ID]; ok {
			if mk.Cleared {
				mi.ClearedBy = mk.By
			} else {
				mi.Marked, mi.MarkedBy, mi.MarkedAt = true, mk.By, mk.At
			}
		}
		v.Matches[m.ID] = mi
	}
	mi.Players = append(mi.Players, id)
}

func derive(p *Player, now time.Time) {
	if p.Profile == nil {
		return
	}
	recent := slices.Clone(p.Profile.RecentMatches)
	sort.Slice(recent, func(i, j int) bool { return recent[i].FinishedAt > recent[j].FinishedAt })
	for i, m := range recent {
		if i == 0 {
			switch m.Outcome {
			case "win":
				p.Streak = 1
			case "loss":
				p.Streak = -1
			default:
				break
			}
			continue
		}
		if (p.Streak > 0 && m.Outcome == "win") || (p.Streak < 0 && m.Outcome == "loss") {
			if p.Streak > 0 {
				p.Streak++
			} else {
				p.Streak--
			}
			continue
		}
		break
	}
	var cols []struct {
		outcome string
		rating  *float64
	}
	for i := min(10, len(recent)) - 1; i >= 0; i-- {
		outcome := recent[i].Outcome
		if outcome != "win" && outcome != "loss" && outcome != "tie" {
			outcome = "tie"
		}
		p.Form = append(p.Form, outcome)
		cols = append(cols, struct {
			outcome string
			rating  *float64
		}{outcome, recent[i].LeetifyRating})
		if r := recent[i].LeetifyRating; ok(r) {
			p.Spark = append(p.Spark, *r)
		}
	}
	lo, hi, any := 0.0, 0.0, false
	for _, c := range cols {
		if ok(c.rating) {
			if !any || *c.rating < lo {
				lo = *c.rating
			}
			if !any || *c.rating > hi {
				hi = *c.rating
			}
			any = true
		}
	}
	if hi-lo < 1e-9 {
		hi = lo + 1
	}
	for _, c := range cols {
		h := 12.0
		if ok(c.rating) {
			h = 18 + (*c.rating-lo)/(hi-lo)*82
		}
		p.Columns = append(p.Columns, Column{Outcome: c.outcome, H: fmt.Sprintf("%.0f%%", h)})
	}

	kills, deaths := 0, 0
	maps := map[string]*PlayerMap{}
	ratingSum := map[string]float64{}
	ratingN := map[string]int{}
	weekAgo := now.Add(-7 * 24 * time.Hour)
	for i := range p.Matches {
		m := &p.Matches[i]
		kills += m.Kills
		deaths += m.Deaths
		p.Aces += m.Multi5k
		p.Quads += m.Multi4k
		if m.FinishedAt.After(weekAgo) {
			p.Week++
		}
		if ok(m.Rating) && (p.BestMatch == nil || *m.Rating > *p.BestMatch.Rating) {
			p.BestMatch = m
		}
		pm := maps[m.Map]
		if pm == nil {
			pm = &PlayerMap{Map: m.Map}
			maps[m.Map] = pm
		}
		pm.Matches++
		if m.Outcome == "win" {
			pm.Wins++
		}
		if ok(m.Rating) {
			ratingSum[m.Map] += *m.Rating
			ratingN[m.Map]++
		}
		if p.HistTo.IsZero() || m.FinishedAt.After(p.HistTo) {
			p.HistTo = m.FinishedAt
		}
		if p.HistFrom.IsZero() || m.FinishedAt.Before(p.HistFrom) {
			p.HistFrom = m.FinishedAt
		}
	}
	if deaths > 0 {
		kd := float64(kills) / float64(deaths)
		p.KD = &kd
	}
	for name, pm := range maps {
		if n := ratingN[name]; n > 0 {
			avg := ratingSum[name] / float64(n)
			pm.Rating = &avg
		}
		p.Maps = append(p.Maps, *pm)
	}
	slices.SortFunc(p.Maps, func(a, b PlayerMap) int {
		return cmp.Or(cmp.Compare(b.Matches, a.Matches), strings.Compare(a.Map, b.Map))
	})
	p.Insights = BuildInsights(p.Matches)
}

// buildFeed junta as partidas de todo mundo: uma partida com três amigos vira um item só.
// list escolhe quais partidas de cada um entram (as da conta ou as fora dela).
func buildFeed(v *View, list func(*Player) []store.PlayerMatch) []FeedItem {
	type key struct {
		id   string
		mine int
		them int
	}
	items := map[key]*FeedItem{}
	for _, p := range v.Players {
		for _, m := range list(p) {
			k := key{m.ID, m.MyScore, m.TheirScore}
			it := items[k]
			if it == nil {
				it = &FeedItem{MatchID: m.ID, At: m.FinishedAt, Map: m.Map, DataSource: m.DataSource,
					Outcome: m.Outcome, MyScore: m.MyScore, TheirScore: m.TheirScore}
				items[k] = it
			}
			it.Players = append(it.Players, FeedPlayer{ID: p.ID, Kills: m.Kills, Deaths: m.Deaths, Rating: m.Rating, Multi5k: m.Multi5k, Multi4k: m.Multi4k})
		}
	}
	out := make([]FeedItem, 0, len(items))
	for _, it := range items {
		slices.SortFunc(it.Players, func(a, b FeedPlayer) int {
			return cmp.Or(cmp.Compare(rating(b.Rating), rating(a.Rating)), strings.Compare(a.ID, b.ID))
		})
		out = append(out, *it)
	}
	// A mesma partida pode vir duas vezes, com amigos dos dois lados (13–7 e 7–13): o placar
	// desempata, senão a ordem dependia do map e a home mudava sem os dados mudarem.
	slices.SortFunc(out, func(a, b FeedItem) int {
		return cmp.Or(b.At.Compare(a.At), strings.Compare(a.MatchID, b.MatchID),
			cmp.Compare(b.MyScore, a.MyScore), cmp.Compare(a.TheirScore, b.TheirScore))
	})
	return out
}

// rankedMatches deixa de fora as partidas de quem está fora do ranking (Unranked).
func rankedMatches(list func(*Player) []store.PlayerMatch) func(*Player) []store.PlayerMatch {
	return func(p *Player) []store.PlayerMatch {
		if p.Unranked {
			return nil
		}
		return list(p)
	}
}

func rating(r *float64) float64 {
	if ok(r) {
		return *r
	}
	return math.Inf(-1)
}

// buildDuos conta cada partida uma vez por dupla, a partir dos itens do feed.
func buildDuos(feed []FeedItem) []Duo {
	type pair struct{ a, b string }
	duos := map[pair]*Duo{}
	for _, it := range feed {
		for i := 0; i < len(it.Players); i++ {
			for j := i + 1; j < len(it.Players); j++ {
				k := pair{it.Players[i].ID, it.Players[j].ID}
				if k.b < k.a {
					k.a, k.b = k.b, k.a
				}
				d := duos[k]
				if d == nil {
					d = &Duo{A: k.a, B: k.b}
					duos[k] = d
				}
				d.Matches++
				if it.Outcome == "win" {
					d.Wins++
				}
			}
		}
	}
	out := make([]Duo, 0, len(duos))
	for _, d := range duos {
		out = append(out, *d)
	}
	slices.SortFunc(out, func(a, b Duo) int {
		return cmp.Or(cmp.Compare(b.Matches, a.Matches), cmp.Compare(b.Wins, a.Wins), strings.Compare(a.A+a.B, b.A+b.B))
	})
	return out
}

// buildMates monta o "Com quem joga" de cada um. Quem está fora do ranking não aparece no de
// ninguém, mas o dele, no próprio perfil, continua com quem é da matilha.
func buildMates(v *View, duos []Duo) {
	for _, d := range duos {
		a, b := v.ByID[d.A], v.ByID[d.B]
		if !b.Unranked {
			a.Mates = append(a.Mates, MateStat{ID: d.B, Matches: d.Matches, Wins: d.Wins, WinsKnown: true})
		}
		if !a.Unranked {
			b.Mates = append(b.Mates, MateStat{ID: d.A, Matches: d.Matches, Wins: d.Wins, WinsKnown: true})
		}
	}
	var owner *Player
	for _, p := range v.Players {
		if strings.EqualFold(p.Name, "Zuza") {
			owner = p
			break
		}
	}
	if owner != nil {
		for _, c := range v.Companions {
			if c.Together > 0 {
				owner.Mates = append(owner.Mates, MateStat{ID: c.ID, Matches: c.Together})
			}
		}
	}
	for _, p := range v.Players {
		slices.SortFunc(p.Mates, func(a, b MateStat) int {
			return cmp.Or(cmp.Compare(b.Matches, a.Matches), strings.Compare(a.ID, b.ID))
		})
	}
}

// BestDuo é a dupla com melhor aproveitamento entre as que jogaram pelo menos minMatches juntas.
func (v *View) BestDuo(minMatches int) *Duo {
	var best *Duo
	for i := range v.Duos {
		d := &v.Duos[i]
		if d.Matches < minMatches || v.ByID[d.A].Unranked || v.ByID[d.B].Unranked {
			continue
		}
		if best == nil || d.Wins*best.Matches > best.Wins*d.Matches ||
			(d.Wins*best.Matches == best.Wins*d.Matches && d.Matches > best.Matches) {
			best = d
		}
	}
	return best
}

func buildGroupMaps(v *View) []GroupMap {
	agg := map[string]*GroupMap{}
	for _, it := range v.Feed {
		g := agg[it.Map]
		if g == nil {
			g = &GroupMap{Map: it.Map}
			agg[it.Map] = g
		}
		g.Matches++
		if it.Outcome == "win" {
			g.Wins++
		}
	}
	for _, p := range v.Players {
		for _, pm := range p.Maps {
			g := agg[pm.Map]
			if g == nil || p.Unranked || pm.Matches < 5 || !ok(pm.Rating) {
				continue
			}
			if g.Best == "" || *pm.Rating > g.BestRating {
				g.Best, g.BestRating = p.ID, *pm.Rating
			}
		}
	}
	out := make([]GroupMap, 0, len(agg))
	for _, g := range agg {
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b GroupMap) int {
		return cmp.Or(cmp.Compare(b.Matches, a.Matches), strings.Compare(a.Map, b.Map))
	})
	return out
}
