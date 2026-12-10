// Package mix guarda os mixes que a matilha marca no grupo: quem entrou, os
// times sorteados, a chave do mini torneio e o placar de cada jogo.
//
// O arquivo é DATA_DIR/mix.json. Na troca de versão as duas instâncias podem
// escrever, então toda escrita trava o arquivo (flock) e relê antes de mexer.
package mix

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	mrand "math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zuzawerewolf/BNF/internal/store"
)

const (
	// MaxTeams é o máximo de times num mix. Quem sobra fica na reserva.
	MaxTeams = 4
	// MaxPlayers é o tamanho máximo da lista, contando a reserva.
	MaxPlayers = 24
	// MaxTitle é o tamanho máximo do título, em caracteres.
	MaxTitle = 60
	// MaxKept é quantos mixes ficam guardados; os mais velhos saem primeiro.
	MaxKept = 200
	// ActiveFor é por quanto tempo um mix aberto ou em jogo continua valendo no grupo.
	ActiveFor = 24 * time.Hour
	// ClipWindow é por quanto tempo depois de fechar um clipe mandado entra no mix.
	ClipWindow = 12 * time.Hour
	// LateGrace é a folga depois do horário marcado antes de o lobby sem placar
	// expirar. É larga para não sumir com um mix que ainda está rolando.
	LateGrace = 6 * time.Hour
	// StaleAfter é quanto tempo um lobby sem horário fica de pé, contado de quando abriu.
	StaleAfter = 24 * time.Hour
)

// Estados de um mix.
const (
	StateOpen     = "open"
	StateClosed   = "closed"
	StateDone     = "done"
	StateCanceled = "canceled"
)

var (
	ErrNotFound   = errors.New("mix não encontrado")
	ErrFull       = errors.New("lista cheia")
	ErrIn         = errors.New("já está na lista")
	ErrNotIn      = errors.New("não está na lista")
	ErrState      = errors.New("o mix não está nesse passo")
	ErrFew        = errors.New("gente de menos para dois times")
	ErrGame       = errors.New("jogo não existe ou ainda não tem os dois times")
	ErrNotCaptain = errors.New("não é a vez desse capitão")
)

// Player é alguém na lista. Steam vazio quer dizer que a pessoa é de fora da matilha.
type Player struct {
	Name   string  `json:"name"`
	Steam  string  `json:"steam64_id,omitempty"`
	TG     int64   `json:"tg,omitempty"`
	Rating float64 `json:"rating,omitempty"`
}

// Guest diz se a pessoa não está no site.
func (p Player) Guest() bool { return p.Steam == "" }

type Team struct {
	Name    string   `json:"name"`
	Players []Player `json:"players"`
}

// Rating é a média da nota do time, usada só para mostrar o equilíbrio.
func (t Team) Rating() float64 {
	if len(t.Players) == 0 {
		return 0
	}
	sum := 0.0
	for _, p := range t.Players {
		sum += p.Rating
	}
	return sum / float64(len(t.Players))
}

// Game é um jogo da chave. A e B são índices de Teams; -1 quer dizer que o
// time sai do vencedor de FromA ou FromB.
type Game struct {
	A      int    `json:"a"`
	B      int    `json:"b"`
	FromA  int    `json:"from_a"`
	FromB  int    `json:"from_b"`
	ScoreA int    `json:"score_a,omitempty"`
	ScoreB int    `json:"score_b,omitempty"`
	Winner int    `json:"winner"`
	Match  string `json:"match,omitempty"`
	// Auto diz que o placar veio do Leetify, não de alguém do grupo.
	Auto bool `json:"auto,omitempty"`
}

// Ready diz se o jogo já tem os dois times.
func (g Game) Ready() bool { return g.A >= 0 && g.B >= 0 }

// Played diz se o jogo já tem resultado.
func (g Game) Played() bool { return g.Winner >= 0 }

// Scored diz se o resultado veio com placar.
func (g Game) Scored() bool { return g.ScoreA > 0 || g.ScoreB > 0 }

type Mix struct {
	ID      string   `json:"id"`
	Title   string   `json:"title,omitempty"`
	Map     string   `json:"map,omitempty"`
	Size    int      `json:"size"`
	Chat    int64    `json:"chat,omitempty"`
	Msg     int64    `json:"msg,omitempty"`
	By      int64    `json:"by,omitempty"`
	ByName  string   `json:"by_name,omitempty"`
	State   string   `json:"state"`
	Players []Player `json:"players"`
	Teams   []Team   `json:"teams,omitempty"`
	Bench   []Player `json:"bench,omitempty"`
	Games   []Game   `json:"games,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	ClosedAt  time.Time `json:"closed_at,omitzero"`
	DoneAt    time.Time `json:"done_at,omitzero"`

	// At é o horário marcado (vem de "22h" ou "21:30" no comando); Reminded e Started
	// dizem se o lembrete de 15 minutos e o aviso da hora já saíram.
	At       time.Time `json:"at,omitzero"`
	Reminded bool      `json:"reminded,omitempty"`
	Started  bool      `json:"started,omitempty"`
	// Votes é o voto de mapa de cada um, pelo id do Telegram.
	Votes map[string]string `json:"votes,omitempty"`
	// MVPVotes é o voto de MVP de cada um (id do Telegram → nome de quem jogou).
	MVPVotes map[string]string `json:"mvp_votes,omitempty"`
	// Draft guarda a escolha de times pelos capitães: a fila de quem falta e de quem é a vez.
	Draft *Draft `json:"draft,omitempty"`
	// DraftAt é o último passo da escolha dos capitães (o começo ou a última escolha).
	DraftAt time.Time `json:"draft_at,omitzero"`
	// Veto é o veto de mapas pelos capitães (veto.go). Mix antigo não tem.
	Veto *Veto `json:"veto,omitempty"`
	// How diz como os times saíram: HowDraw, HowDraft ou HowEven (even.go). Mix antigo não tem.
	How string `json:"how,omitempty"`
}

// Draft é a escolha de times pelos capitães, um de cada vez, na ordem 1-2-2-1.
type Draft struct {
	Pool  []Player `json:"pool"`
	Picks int      `json:"picks"`
}

// StateDraft é quando os capitães estão escolhendo.
const StateDraft = "draft"

// Turn é o time (0 ou 1) que escolhe agora. O time 0 tem o capitão de maior nota,
// então o time 1 escolhe primeiro e depois cada um escolhe dois: 1, 0, 0, 1, 1, 0...
func (d *Draft) Turn() int {
	if (d.Picks+1)/2%2 == 0 {
		return 1
	}
	return 0
}

// StartDraft fecha a lista e põe os dois de maior nota como capitães.
// Só para dois times; quem sobra vai para a reserva como no sorteio.
func (m *Mix) StartDraft(now time.Time) error {
	if m.State != StateOpen {
		return ErrState
	}
	k, per := Shape(len(m.Players), m.Size)
	if k < 2 {
		return ErrFew
	}
	playing := slices.Clone(m.Players[:2*per])
	m.Bench = slices.Clone(m.Players[2*per:])
	slices.SortStableFunc(playing, func(a, b Player) int { return cmp.Compare(b.Rating, a.Rating) })
	m.Teams = []Team{{Name: TeamNames[0], Players: []Player{playing[0]}}, {Name: TeamNames[1], Players: []Player{playing[1]}}}
	m.Draft = &Draft{Pool: playing[2:]}
	m.DraftAt = now
	m.State = StateDraft
	m.How = HowDraft
	// Com veto, voto de mapa não vale: o mapa sai dos capitães.
	if m.Map == "" && !m.AutoVeto(2) {
		m.Map = m.VoteWinner()
	}
	if len(m.Draft.Pool) == 0 {
		m.finishDraft(now)
	}
	return nil
}

// Captain diz se o id do Telegram é o capitão do time t.
func (m Mix) Captain(t int, tg int64) bool {
	return tg != 0 && t < len(m.Teams) && len(m.Teams[t].Players) > 0 && m.Teams[t].Players[0].TG == tg
}

// Pick: o capitão da vez escolhe alguém da fila pelo nome.
func (m *Mix) Pick(tg int64, name string, admin bool, now time.Time) error {
	if m.State != StateDraft || m.Draft == nil {
		return ErrState
	}
	t := m.Draft.Turn()
	if !m.Captain(t, tg) && !admin && m.Teams[t].Players[0].TG != 0 {
		return ErrNotCaptain
	}
	i := slices.IndexFunc(m.Draft.Pool, func(p Player) bool { return p.Name == name })
	if i < 0 {
		return ErrNotIn
	}
	m.Teams[t].Players = append(m.Teams[t].Players, m.Draft.Pool[i])
	m.Draft.Pool = slices.Delete(m.Draft.Pool, i, i+1)
	m.Draft.Picks++
	m.DraftAt = now
	if len(m.Draft.Pool) == 0 {
		m.finishDraft(now)
	}
	return nil
}

func (m *Mix) finishDraft(now time.Time) {
	m.Draft = nil
	m.Games = bracket(2)
	m.State = StateClosed
	m.ClosedAt = now
	m.autoVeto()
}

// VoteMVP guarda o voto de MVP depois que sai o campeão.
func (m *Mix) VoteMVP(tg int64, name string) error {
	if m.State != StateDone {
		return ErrState
	}
	ok := false
	for _, t := range m.Teams {
		if slices.ContainsFunc(t.Players, func(p Player) bool { return p.Name == name }) {
			ok = true
		}
	}
	if !ok {
		return ErrNotIn
	}
	if m.MVPVotes == nil {
		m.MVPVotes = map[string]string{}
	}
	m.MVPVotes[strconv.FormatInt(tg, 10)] = name
	return nil
}

// MVP é o mais votado e quantos votos teve.
func (m Mix) MVP() (string, int) {
	count := map[string]int{}
	for _, n := range m.MVPVotes {
		count[n]++
	}
	best, n := "", 0
	for name, c := range count {
		if c > n || (c == n && name < best) {
			best, n = name, c
		}
	}
	return best, n
}

// Elo é a pontuação de mix de cada um: começa em 1000 e cada jogo mexe pela
// diferença entre a média dos dois times (fórmula do Elo, K=32).
func Elo(list []Mix) map[string]float64 {
	elo := map[string]float64{}
	key := func(p Player) string {
		if p.Steam != "" {
			return p.Steam
		}
		return "nome:" + p.Name
	}
	get := func(p Player) float64 {
		if v, ok := elo[key(p)]; ok {
			return v
		}
		return 1000
	}
	avg := func(t Team) float64 {
		s := 0.0
		for _, p := range t.Players {
			s += get(p)
		}
		return s / float64(max(1, len(t.Players)))
	}
	ordered := slices.Clone(list)
	slices.SortFunc(ordered, func(a, b Mix) int { return a.CreatedAt.Compare(b.CreatedAt) })
	for _, m := range ordered {
		for _, g := range m.Games {
			if !g.Played() || !g.Ready() {
				continue
			}
			ta, tb := m.Teams[g.A], m.Teams[g.B]
			ea := 1 / (1 + math.Pow(10, (avg(tb)-avg(ta))/400))
			sa := 0.0
			if g.Winner == g.A {
				sa = 1
			}
			d := 32 * (sa - ea)
			for _, p := range ta.Players {
				elo[key(p)] = get(p) + d
			}
			for _, p := range tb.Players {
				elo[key(p)] = get(p) - d
			}
		}
	}
	return elo
}

var brt = time.FixedZone("BRT", -3*60*60)

// parseHour lê "22h", "22h30", "21:30" ou "9h".
func parseHour(w string) (int, int, bool) {
	w = strings.ToLower(w)
	var h, mi int
	if n, _ := fmt.Sscanf(w, "%dh%d", &h, &mi); n >= 1 && strings.Contains(w, "h") {
		if n == 1 {
			mi = 0
		}
	} else if n, _ := fmt.Sscanf(w, "%d:%d", &h, &mi); n == 2 {
	} else {
		return 0, 0, false
	}
	if h < 0 || h > 23 || mi < 0 || mi > 59 {
		return 0, 0, false
	}
	return h, mi, true
}

// TeamNames são os nomes dos times, na ordem do sorteio.
var TeamNames = []string{"Azul", "Vermelho", "Verde", "Amarelo"}

// TeamIcons acompanham TeamNames.
var TeamIcons = []string{"🔵", "🔴", "🟢", "🟡"}

// Icon devolve a bolinha do time i.
func Icon(i int) string {
	if i < 0 || i >= len(TeamIcons) {
		return "⚪"
	}
	return TeamIcons[i]
}

// New monta um mix aberto a partir do texto do comando, como "hoje 22h mirage" ou "2x2 agora".
func New(text string, now time.Time) Mix {
	m := Mix{ID: newID(), Size: 5, State: StateOpen, CreatedAt: now, Players: []Player{}}
	var rest []string
	tomorrow := false
	hour, minute, hasHour := 0, 0, false
	for _, w := range strings.Fields(text) {
		lw := strings.ToLower(w)
		if lw == "amanhã" || lw == "amanha" {
			tomorrow = true
		}
		if h, mi, ok := parseHour(lw); ok && !hasHour {
			hour, minute, hasHour = h, mi, true
		}
		switch {
		case lw == "2x2" || lw == "wingman":
			m.Size = 2
		case lw == "3x3":
			m.Size = 3
		case lw == "4x4":
			m.Size = 4
		case lw == "5x5":
			m.Size = 5
		default:
			if id, ok := FindMap(lw); ok && m.Map == "" {
				m.Map = id
				continue
			}
			rest = append(rest, w)
		}
	}
	m.Title = cut(strings.Join(rest, " "), MaxTitle)
	if hasHour {
		t := now.In(brt)
		at := time.Date(t.Year(), t.Month(), t.Day(), hour, minute, 0, 0, brt)
		if tomorrow || at.Before(t.Add(-time.Hour)) {
			at = at.AddDate(0, 0, 1)
		}
		m.At = at.UTC()
	}
	return m
}

// Vote guarda o voto de mapa de alguém. Votar de novo troca o voto.
func (m *Mix) Vote(tg int64, mapID string) error {
	if m.State != StateOpen && !(m.State == StateClosed && !m.anyPlayed()) {
		return ErrState
	}
	if m.Votes == nil {
		m.Votes = map[string]string{}
	}
	m.Votes[strconv.FormatInt(tg, 10)] = mapID
	return nil
}

// VoteCount conta os votos de cada mapa.
func (m Mix) VoteCount() map[string]int {
	out := map[string]int{}
	for _, v := range m.Votes {
		out[v]++
	}
	return out
}

// VoteWinner é o mapa mais votado; empate fica com o nome em ordem alfabética.
func (m Mix) VoteWinner() string {
	best, n := "", 0
	for mp, c := range m.VoteCount() {
		if c > n || (c == n && mp < best) {
			best, n = mp, c
		}
	}
	return best
}

// Rematch abre um mix novo com a mesma galera, para a revanche.
func Rematch(old Mix, now time.Time) Mix {
	// O mapa que sobrou do veto não vira mapa marcado: a revanche veta de novo.
	mp := old.Map
	if old.Veto != nil {
		mp = old.Veto.Prev
	}
	m := Mix{ID: newID(), Size: old.Size, Map: mp, State: StateOpen, CreatedAt: now, Chat: old.Chat,
		Title: "revanche", Players: slices.Clone(old.Players)}
	return m
}

// Wins conta quantos mixes cada um ganhou (estava no time campeão), pelo steam64 ou pelo nome.
func Wins(list []Mix) map[string]int {
	out := map[string]int{}
	for _, m := range list {
		c := m.Champion()
		if m.State != StateDone || c < 0 || c >= len(m.Teams) {
			continue
		}
		for _, p := range m.Teams[c].Players {
			key := p.Steam
			if key == "" {
				key = "nome:" + p.Name
			}
			out[key]++
		}
	}
	return out
}

var maps = map[string]string{
	"mirage": "de_mirage", "inferno": "de_inferno", "nuke": "de_nuke", "ancient": "de_ancient",
	"anubis": "de_anubis", "dust2": "de_dust2", "dust": "de_dust2", "d2": "de_dust2", "train": "de_train",
	"overpass": "de_overpass", "cache": "de_cache", "vertigo": "de_vertigo", "office": "cs_office", "italy": "cs_italy",
}

// FindMap reconhece o nome curto de um mapa ("mirage", "de_mirage", "d2").
func FindMap(w string) (string, bool) {
	w = strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(w), "de_"), "cs_")
	id, ok := maps[w]
	return id, ok
}

func cut(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func newID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Active diz se o mix ainda está valendo no grupo.
func (m Mix) Active(now time.Time) bool {
	return (m.State == StateOpen || m.State == StateClosed || m.State == StateDraft) && now.Sub(m.CreatedAt) < ActiveFor
}

// ExpiresAt é quando o lobby sem placar vence. Vale o mais tarde entre: o horário marcado
// mais LateGrace (sem horário, a criação mais StaleAfter); com os capitães escolhendo, o
// último passo da escolha mais LateGrace; com os times prontos, o sorteio mais ClipWindow,
// que é até quando a bot ainda procura o placar no Leetify e um clipe entra no mix.
func (m Mix) ExpiresAt() time.Time {
	end := m.CreatedAt.Add(StaleAfter)
	if !m.At.IsZero() {
		end = m.At.Add(LateGrace)
	}
	if m.State == StateDraft && m.DraftAt.After(end.Add(-LateGrace)) {
		end = m.DraftAt.Add(LateGrace)
	}
	if m.State == StateClosed && m.ClosedAt.After(end.Add(-ClipWindow)) {
		end = m.ClosedAt.Add(ClipWindow)
	}
	return end
}

// Expired diz se o lobby passou da data sem placar e deve sair (ExpiresAt). Mix com
// algum jogo anotado segue o fluxo normal, e encerrado ou cancelado nunca expira.
func (m Mix) Expired(now time.Time) bool {
	if m.State != StateOpen && m.State != StateDraft && m.State != StateClosed {
		return false
	}
	if m.anyPlayed() {
		return false
	}
	return now.After(m.ExpiresAt())
}

// Need é quantos faltam para fechar o primeiro confronto completo.
func (m Mix) Need() int { return max(0, 2*m.Size-len(m.Players)) }

// Index acha a pessoa na lista pelo Telegram (ou pelo nome, para quem foi posto por outro).
func (m Mix) Index(tg int64, name string) int {
	for i, p := range m.Players {
		if tg != 0 && p.TG == tg {
			return i
		}
		if tg == 0 && strings.EqualFold(p.Name, name) {
			return i
		}
	}
	return -1
}

// Has diz se alguém do Telegram está no mix, na lista ou nos times.
func (m Mix) Has(tg int64) bool {
	if tg == 0 {
		return false
	}
	return m.Index(tg, "") >= 0
}

// Join põe alguém no fim da lista.
func (m *Mix) Join(p Player) error {
	if m.State != StateOpen {
		return ErrState
	}
	p.Name = cut(p.Name, 32)
	if p.Name == "" {
		return ErrNotIn
	}
	if m.Index(p.TG, p.Name) >= 0 || (p.Steam != "" && slices.ContainsFunc(m.Players, func(q Player) bool { return q.Steam == p.Steam })) {
		return ErrIn
	}
	if len(m.Players) >= MaxPlayers {
		return ErrFull
	}
	m.Players = append(m.Players, p)
	return nil
}

// Leave tira alguém da lista.
func (m *Mix) Leave(tg int64, name string) error {
	if m.State != StateOpen {
		return ErrState
	}
	i := m.Index(tg, name)
	if i < 0 {
		return ErrNotIn
	}
	m.Players = slices.Delete(m.Players, i, i+1)
	return nil
}

// Shape diz quantos times e de quantos jogadores saem de n pessoas.
// Com menos gente que dois times cheios, os dois times encolhem.
func Shape(n, size int) (teams, per int) {
	if size < 1 {
		size = 5
	}
	if n >= 2*size {
		return min(MaxTeams, n/size), size
	}
	if n < 2 {
		return 0, 0
	}
	return 2, n / 2
}

// Draw fecha a lista e sorteia os times. Quem chegou primeiro joga; quem
// sobra fica na reserva. Os times saem equilibrados pela nota de cada um, e
// rng mexe um pouco na ordem para "sortear de novo" dar outro resultado.
func (m *Mix) Draw(rng *mrand.Rand, now time.Time) error {
	return m.form(now, HowDraw, func(ps []Player, k int) []Team { return balance(ps, k, rng) })
}

// form fecha a lista e monta os times com split. Serve ao sorteio e ao equilíbrio.
func (m *Mix) form(now time.Time, how string, split func([]Player, int) []Team) error {
	if m.State != StateOpen && !(m.State == StateClosed && !m.anyPlayed()) {
		return ErrState
	}
	k, per := Shape(len(m.Players), m.Size)
	if k < 2 {
		return ErrFew
	}
	// Times novos, veto novo: o veto de antes cai e o mapa volta ao que era.
	m.resetVeto()
	if m.Map == "" && !m.AutoVeto(k) {
		m.Map = m.VoteWinner()
	}
	playing := slices.Clone(m.Players[:k*per])
	m.Bench = slices.Clone(m.Players[k*per:])
	m.Teams = split(playing, k)
	m.Games = bracket(k)
	m.State = StateClosed
	m.How = how
	m.ClosedAt = now
	m.autoVeto()
	return nil
}

func (m Mix) anyPlayed() bool {
	return slices.ContainsFunc(m.Games, Game.Played)
}

// Reopen volta para a lista, desfazendo os times. Só antes do primeiro resultado.
func (m *Mix) Reopen() error {
	if (m.State != StateClosed && m.State != StateDraft) || m.anyPlayed() {
		return ErrState
	}
	m.Draft = nil
	m.resetVeto()
	m.State = StateOpen
	m.Teams, m.Bench, m.Games = nil, nil, nil
	m.ClosedAt = time.Time{}
	m.How = ""
	return nil
}

// balance divide em k times: ordena pela nota com um pouco de ruído, distribui
// em serpentina (1-2-2-1) e depois troca pares enquanto a diferença cair.
func balance(ps []Player, k int, rng *mrand.Rand) []Team {
	type cand struct {
		p   Player
		key float64
	}
	cs := make([]cand, len(ps))
	for i, p := range ps {
		noise := 0.0
		if rng != nil {
			noise = (rng.Float64()*2 - 1) * 6
		}
		cs[i] = cand{p, p.Rating + noise}
	}
	slices.SortStableFunc(cs, func(a, b cand) int { return cmp.Compare(b.key, a.key) })
	teams := make([]Team, k)
	for i := range teams {
		teams[i].Name = TeamNames[i]
	}
	for i, c := range cs {
		round, pos := i/k, i%k
		if round%2 == 1 {
			pos = k - 1 - pos
		}
		teams[pos].Players = append(teams[pos].Players, c.p)
	}
	swaps(teams)
	sortTeams(teams)
	return teams
}

// swaps troca jogadores entre times enquanto a soma dos quadrados dos desvios
// (de cada time para a média) cair. Olhar todos os times, e não só o maior e o
// menor, evita empacar quando são 3 ou 4.
func swaps(teams []Team) {
	for pass := 0; pass < 50; pass++ {
		best, improved := deviation(teams), false
		for a := range teams {
			for b := a + 1; b < len(teams); b++ {
				for i := range teams[a].Players {
					for j := range teams[b].Players {
						teams[a].Players[i], teams[b].Players[j] = teams[b].Players[j], teams[a].Players[i]
						if d := deviation(teams); d < best-1e-6 {
							best, improved = d, true
							continue
						}
						teams[a].Players[i], teams[b].Players[j] = teams[b].Players[j], teams[a].Players[i]
					}
				}
			}
		}
		if !improved {
			return
		}
	}
}

// deviation é a soma dos quadrados da diferença entre a soma de cada time e a média.
func deviation(teams []Team) float64 {
	sums := make([]float64, len(teams))
	mean := 0.0
	for i, t := range teams {
		for _, p := range t.Players {
			sums[i] += p.Rating
		}
		mean += sums[i] / float64(len(teams))
	}
	d := 0.0
	for _, s := range sums {
		d += (s - mean) * (s - mean)
	}
	return d
}

// spread é a diferença entre a maior e a menor soma de nota dos times.
func spread(teams []Team) float64 {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, t := range teams {
		s := 0.0
		for _, p := range t.Players {
			s += p.Rating
		}
		lo, hi = min(lo, s), max(hi, s)
	}
	return hi - lo
}

// sortTeams põe cada time em ordem de nota, do maior para o menor.
func sortTeams(teams []Team) {
	for i := range teams {
		slices.SortStableFunc(teams[i].Players, func(a, b Player) int { return cmp.Compare(b.Rating, a.Rating) })
	}
}

// bracket monta a chave: 2 times jogam uma vez; 3 times fazem rei da mesa
// (quem ganha o primeiro pega o terceiro); 4 times fazem semifinal e final.
func bracket(k int) []Game {
	g := func(a, b, fa, fb int) Game { return Game{A: a, B: b, FromA: fa, FromB: fb, Winner: -1} }
	switch k {
	case 2:
		return []Game{g(0, 1, -1, -1)}
	case 3:
		return []Game{g(0, 1, -1, -1), g(-1, 2, 0, -1)}
	default:
		return []Game{g(0, 3, -1, -1), g(1, 2, -1, -1), g(-1, -1, 0, 1)}
	}
}

// Final é o último jogo da chave.
func (m Mix) Final() int { return len(m.Games) - 1 }

// GameLabel é o nome do jogo i na chave.
func (m Mix) GameLabel(i int) string {
	switch {
	case len(m.Games) == 1:
		return "Jogo"
	case i == m.Final():
		return "Final"
	case len(m.Games) == 3:
		return "Semi " + string(rune('1'+i))
	default:
		return "Abertura"
	}
}

// Next é o primeiro jogo pronto e sem resultado, ou -1.
func (m Mix) Next() int {
	for i, g := range m.Games {
		if g.Ready() && !g.Played() {
			return i
		}
	}
	return -1
}

// Champion é o time campeão, ou -1.
func (m Mix) Champion() int {
	if len(m.Games) == 0 {
		return -1
	}
	return m.Games[m.Final()].Winner
}

// Result grava o vencedor do jogo gi (0 = lado A, 1 = lado B) e o placar, se veio.
// Trocar um resultado já dado apaga os jogos seguintes que mudaram de time.
func (m *Mix) Result(gi, side, scoreA, scoreB int, match string, auto bool, now time.Time) error {
	if m.State != StateClosed && m.State != StateDone {
		return ErrState
	}
	if gi < 0 || gi >= len(m.Games) || !m.Games[gi].Ready() || side < 0 || side > 1 {
		return ErrGame
	}
	// Placar no meio do veto: o veto para e o mapa volta ao de antes (ou ao da partida, via PlayedOn).
	m.PlayedOn("")
	g := &m.Games[gi]
	g.Winner = g.A
	if side == 1 {
		g.Winner = g.B
	}
	g.ScoreA, g.ScoreB, g.Match, g.Auto = scoreA, scoreB, match, auto
	m.advance()
	if m.Champion() >= 0 {
		if m.State != StateDone {
			m.DoneAt = now
		}
		m.State = StateDone
	} else {
		m.State = StateClosed
		m.DoneAt = time.Time{}
	}
	return nil
}

// advance leva os vencedores para os jogos seguintes.
func (m *Mix) advance() {
	for i := range m.Games {
		g := &m.Games[i]
		changed := false
		if g.FromA >= 0 {
			if w := m.Games[g.FromA].Winner; w != g.A {
				g.A, changed = w, true
			}
		}
		if g.FromB >= 0 {
			if w := m.Games[g.FromB].Winner; w != g.B {
				g.B, changed = w, true
			}
		}
		if changed {
			g.Winner, g.ScoreA, g.ScoreB, g.Match, g.Auto = -1, 0, 0, "", false
		}
	}
}

// Cancel encerra sem jogo.
func (m *Mix) Cancel() error {
	if m.State == StateDone || m.State == StateCanceled {
		return ErrState
	}
	m.State = StateCanceled
	return nil
}

// Matches devolve as partidas recentes de um jogador da matilha.
type Matches func(steam string) []store.PlayerMatch

// Detect procura no Leetify a partida do próximo jogo: uma que terminou depois
// de o mix fechar, com gente dos dois times, cada lado com o próprio resultado.
// Devolve o lado vencedor e o placar visto pelo lado A.
func (m Mix) Detect(gi int, matches Matches) (side, scoreA, scoreB int, id string, ok bool) {
	if gi < 0 || gi >= len(m.Games) || !m.Games[gi].Ready() || m.Games[gi].Played() || m.ClosedAt.IsZero() {
		return 0, 0, 0, "", false
	}
	used := map[string]bool{}
	for _, g := range m.Games {
		if g.Match != "" {
			used[g.Match] = true
		}
	}
	from, to := m.ClosedAt.Add(-15*time.Minute), m.ClosedAt.Add(ClipWindow)
	type seen struct {
		a, b   int
		pm     store.PlayerMatch
		fromA  bool
		finish time.Time
	}
	found := map[string]*seen{}
	scan := func(t Team, isA bool) {
		for _, p := range t.Players {
			if p.Steam == "" {
				continue
			}
			for _, pm := range matches(p.Steam) {
				if used[pm.ID] || pm.FinishedAt.Before(from) || pm.FinishedAt.After(to) {
					continue
				}
				s := found[pm.ID]
				if s == nil {
					s = &seen{finish: pm.FinishedAt}
					found[pm.ID] = s
				}
				if isA {
					s.a++
					if !s.fromA {
						s.pm, s.fromA = pm, true
					}
				} else {
					s.b++
					if s.pm.ID == "" {
						s.pm = pm
					}
				}
			}
		}
	}
	g := m.Games[gi]
	scan(m.Teams[g.A], true)
	scan(m.Teams[g.B], false)
	var best *seen
	for _, s := range found {
		if s.a == 0 || s.b == 0 || s.pm.Outcome == "tie" || s.pm.Outcome == "" {
			continue
		}
		if best == nil || s.finish.Before(best.finish) {
			best = s
		}
	}
	if best == nil {
		return 0, 0, 0, "", false
	}
	pm := best.pm
	aWon := pm.Outcome == "win"
	sa, sb := pm.MyScore, pm.TheirScore
	if !best.fromA {
		aWon = !aWon
		sa, sb = sb, sa
	}
	if aWon {
		return 0, sa, sb, pm.ID, true
	}
	return 1, sa, sb, pm.ID, true
}

// Undo apaga o último resultado dado, para corrigir placar errado.
func (m *Mix) Undo() error {
	last := -1
	for i, g := range m.Games {
		if g.Played() {
			last = i
		}
	}
	if last < 0 {
		return ErrGame
	}
	g := &m.Games[last]
	g.Winner, g.ScoreA, g.ScoreB, g.Match, g.Auto = -1, 0, 0, "", false
	m.advance()
	m.State, m.DoneAt = StateClosed, time.Time{}
	return nil
}
