package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/faceit"
	"github.com/Zuzawerewolf/BNF/internal/friends"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/pros"
	"github.com/Zuzawerewolf/BNF/internal/steam"
)

// MaxAge é o limite das diretrizes do Leetify para cache temporário.
const MaxAge = 8 * time.Hour

// PlayerMatch guarda só a linha do próprio jogador de cada partida do /matches.
type PlayerMatch struct {
	ID          string    `json:"id"`
	FinishedAt  time.Time `json:"finished_at"`
	Map         string    `json:"map"`
	DataSource  string    `json:"data_source"`
	Banned      bool      `json:"banned,omitempty"`
	Outcome     string    `json:"outcome"`
	MyScore     int       `json:"my_score"`
	TheirScore  int       `json:"their_score"`
	Kills       int       `json:"kills"`
	Deaths      int       `json:"deaths"`
	Assists     int       `json:"assists"`
	HSKills     int       `json:"hs_kills"`
	Rounds      int       `json:"rounds"`
	Damage      int       `json:"damage"`
	MVPs        int       `json:"mvps"`
	Multi1k     int       `json:"multi1k"`
	Multi2k     int       `json:"multi2k"`
	Multi3k     int       `json:"multi3k"`
	Multi4k     int       `json:"multi4k"`
	Multi5k     int       `json:"multi5k"`
	Rating      *float64  `json:"rating"`
	DPR         *float64  `json:"dpr"`
	FlashThrown int       `json:"flash_thrown"`
	FlashFoe    int       `json:"flash_foe"`
	FlashFriend int       `json:"flash_friend"`

	// Detalhes do /matches para os gráficos do perfil. Ficam como a API entrega: precisão em fração 0–1
	// e reação em segundos. Cache antigo não tem; Full diz se esta linha já veio com eles.
	Full           bool     `json:"full,omitempty"`
	Preaim         *float64 `json:"preaim,omitempty"`
	ReactionTime   *float64 `json:"reaction_time,omitempty"`
	Accuracy       *float64 `json:"accuracy,omitempty"`
	AccuracySpot   *float64 `json:"accuracy_spotted,omitempty"`
	AccuracyHead   *float64 `json:"accuracy_head,omitempty"`
	SprayAccuracy  *float64 `json:"spray_accuracy,omitempty"`
	CounterStrafe  *float64 `json:"counter_strafing,omitempty"`
	UtilityOnDeath *float64 `json:"utility_on_death,omitempty"`
	HEFoes         *float64 `json:"he_foes,omitempty"`
	HEFriends      *float64 `json:"he_friends,omitempty"`
	FlashDuration  *float64 `json:"flash_duration,omitempty"`
	Survived       *float64 `json:"survived,omitempty"`
	CTRating       *float64 `json:"ct_rating,omitempty"`
	TRating        *float64 `json:"t_rating,omitempty"`
	HEThrown       int      `json:"he_thrown,omitempty"`
	MolotovThrown  int      `json:"molotov_thrown,omitempty"`
	SmokeThrown    int      `json:"smoke_thrown,omitempty"`
	FlashKills     int      `json:"flash_kills,omitempty"`
	FlashAssists   int      `json:"flash_assists,omitempty"`
	RoundsWon      int      `json:"rounds_won,omitempty"`
	RoundsLost     int      `json:"rounds_lost,omitempty"`
	TradeKillOpp   int      `json:"trade_kill_opp,omitempty"`
	TradeKills     int      `json:"trade_kills,omitempty"`
	TradedDeathOpp int      `json:"traded_death_opp,omitempty"`
	TradedDeaths   int      `json:"traded_deaths,omitempty"`
	// Opp são os adversários da partida, para vigiar ban depois.
	Opp []Opp `json:"opp,omitempty"`
	// Shots são os tiros disparados: poucos tiros por kill é estilo de AWP.
	Shots int `json:"shots,omitempty"`
}

// Opp é um adversário de uma partida.
type Opp struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type Entry struct {
	Status    leetify.Status   `json:"status"`
	Profile   *leetify.Profile `json:"profile,omitempty"`
	Matches   []PlayerMatch    `json:"matches,omitempty"`
	FetchedAt time.Time        `json:"fetched_at"`
	MatchesAt time.Time        `json:"matches_at"`
}

type Snapshot struct {
	UpdatedAt time.Time        `json:"updated_at"`
	Friends   []friends.Friend `json:"friends"`
	// Companions são quem joga com o Zuza e não está na lista. Não entram na Nota do Grupo.
	Companions []friends.Friend        `json:"companions,omitempty"`
	Entries    map[string]*Entry       `json:"entries"`
	Steam      map[string]steam.Player `json:"steam"`
	SteamAt    time.Time               `json:"steam_at"`
	// SteamStats são horas, carreira, nível e VAC de cada um, buscados de hora em hora.
	SteamStats   map[string]steam.CS2 `json:"steam_stats,omitempty"`
	SteamStatsAt time.Time            `json:"steam_stats_at,omitzero"`
	// Games é o que cada um jogou nas últimas duas semanas, qualquer jogo.
	Games map[string][]steam.Game `json:"games,omitempty"`
	// Playtime guarda os minutos totais de CS2 de cada dia, para as horas por semana.
	Playtime map[string][]DayMinutes `json:"playtime,omitempty"`
	// Inventory é o resumo do inventário público de cada um, lido uma vez por dia.
	Inventory map[string]steam.Inventory `json:"inventory,omitempty"`
	// OppBans é o histórico de ban dos adversários das partidas recentes.
	OppBans map[string]OppBan `json:"opp_bans,omitempty"`
	// OppAim é a nota de Aim de quem jogou com a matilha sem estar na lista. Vence em MaxAge, como
	// todo dado do Leetify. No board fica só o resultado da regra (BoardPlayer.AimFlag), sem o número.
	OppAim map[string]OppAim `json:"opp_aim,omitempty"`
	// Boards são partidas com os dois times. O /profile/matches só traz a linha de quem foi consultado.
	Boards map[string]MatchBoard `json:"boards,omitempty"`
	// Pros são os perfis do Leetify dos pros brasileiros, para o comparativo da aba Pro.
	Pros map[string]*Entry `json:"pros,omitempty"`
	// ProList é a lista de pros (time, apelido); vem de data/pros.json e não vai para o cache.
	ProList []pros.Pro `json:"-"`
	ProsAt  time.Time  `json:"pros_at,omitzero"`
	// ProsFaceit é o CS2 dos pros na FACEIT, para quem não tem Leetify ter algum número.
	ProsFaceit map[string]faceit.Player `json:"pros_faceit,omitempty"`
	// Faceit é o CS2 de cada um na FACEIT. Cada entrada vence pelo Cache-Control da resposta.
	Faceit  map[string]faceit.Player `json:"faceit,omitempty"`
	Clips   []allstar.Clip           `json:"clips,omitempty"`
	ClipsAt time.Time                `json:"clips_at,omitempty"`
	Week    *allstar.Week            `json:"week,omitempty"`
	// Cheaters são as partidas que a matilha marcou como "tinha cheater". Vem de marks.go
	// na hora de montar a view, e não vai para o cache em disco.
	Cheaters map[string]Mark `json:"-"`
	// Rating4 são as conquistas do bônus permanente da Nota do Grupo (rating4.go). Também vem
	// de fora na hora de montar a view e não vai para o cache.
	Rating4 map[string]Rating4 `json:"-"`
}

// BoardScore é o placar de um time na partida completa.
type BoardScore struct {
	Team  int `json:"team"`
	Score int `json:"score"`
}

// BoardPlayer é a linha de alguém na partida completa. Name é o que o Leetify manda,
// em geral o nome da Steam na hora. Quem está na matilha aparece pelo nome do grupo.
type BoardPlayer struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Team    int      `json:"team"`
	Kills   int      `json:"kills"`
	Deaths  int      `json:"deaths"`
	Assists int      `json:"assists"`
	HSKills int      `json:"hs_kills"`
	Rounds  int      `json:"rounds"`
	Damage  int      `json:"damage"`
	Multi3k int      `json:"multi3k,omitempty"`
	Multi4k int      `json:"multi4k,omitempty"`
	Multi5k int      `json:"multi5k,omitempty"`
	Rating  *float64 `json:"rating,omitempty"`
	// O resto serve para comparar os dois times. Precisão em fração 0–1, reação em segundos, preaim em graus.
	CTRating   *float64 `json:"ct_rating,omitempty"`
	TRating    *float64 `json:"t_rating,omitempty"`
	FlashFoe   int      `json:"flash_foe,omitempty"`
	TradeKills int      `json:"trade_kills,omitempty"`
	TradeOpp   int      `json:"trade_opp,omitempty"`
	Accuracy   *float64 `json:"accuracy,omitempty"`
	Preaim     *float64 `json:"preaim,omitempty"`
	Reaction   *float64 `json:"reaction,omitempty"`
	// AimFlag é o resultado da regra de Aim do cheater para quem não está na lista: a nota de Aim
	// do perfil no Leetify era CheatAim ou mais quando o perfil foi lido, logo depois da partida.
	// O número em si fica só em Snapshot.OppAim, que vence em MaxAge. AimRead diz que o perfil já
	// foi lido: perfil privado ou sem conta fica sem marca e não é lido de novo.
	AimFlag bool `json:"aim_flag,omitempty"`
	AimRead bool `json:"aim_read,omitempty"`
}

// CheatAim é a nota de Aim do perfil (rating.aim, 0 a 100) a partir da qual, para cima, quem não
// está na lista é suspeito de cheater. A regra fica em stats; o número mora aqui porque o board
// guarda só o resultado.
const CheatAim = 97.0

// OppAim é a nota de Aim do perfil de alguém de fora da lista, guardada por steam64 para não
// ler o mesmo perfil de novo a cada partida. Aim nil é perfil privado ou sem conta.
type OppAim struct {
	Aim *float64  `json:"aim,omitempty"`
	At  time.Time `json:"at"`
}

// MatchBoard é a partida inteira, os dois times.
type MatchBoard struct {
	ID         string        `json:"id"`
	Map        string        `json:"map"`
	DataSource string        `json:"data_source"`
	FinishedAt time.Time     `json:"finished_at"`
	Banned     bool          `json:"banned,omitempty"`
	Scores     []BoardScore  `json:"scores,omitempty"`
	Players    []BoardPlayer `json:"players,omitempty"`
	// Ver diz até onde a partida foi lida. Placar antigo, sem o detalhe dos dois lados, volta a ser buscado.
	Ver int `json:"ver,omitempty"`
}

// DayMinutes são os minutos totais de CS2 no fim de um dia (horário de Brasília).
type DayMinutes struct {
	Day string `json:"d"`
	Min int    `json:"m"`
}

// OppBan é um adversário com ban: quando foi visto e quando o ban apareceu.
type OppBan struct {
	steam.Ban
	Name      string    `json:"name,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
	// BannedAt é a data estimada do último ban, pela contagem de dias da Steam.
	BannedAt time.Time `json:"banned_at,omitzero"`
}

// Expire apaga o que passou de MaxAge, como pedem as diretrizes do Leetify.
func (s *Snapshot) Expire(now time.Time) {
	if len(s.OppAim) > 0 {
		kept := make(map[string]OppAim, len(s.OppAim))
		for id, a := range s.OppAim {
			if now.Sub(a.At) <= MaxAge {
				kept[id] = a
			}
		}
		s.OppAim = kept
	}
	if len(s.Pros) > 0 {
		kept := make(map[string]*Entry, len(s.Pros))
		for id, e := range s.Pros {
			if e != nil && (e.Status != leetify.StatusOK || now.Sub(e.FetchedAt) <= MaxAge) {
				kept[id] = e
			}
		}
		s.Pros = kept
	}
	if len(s.ProsFaceit) > 0 {
		kept := make(map[string]faceit.Player, len(s.ProsFaceit))
		for id, p := range s.ProsFaceit {
			if p.Fresh(now) {
				kept[id] = p
			}
		}
		s.ProsFaceit = kept
	}
	if len(s.Faceit) > 0 {
		kept := make(map[string]faceit.Player, len(s.Faceit))
		for id, p := range s.Faceit {
			if p.Fresh(now) {
				kept[id] = p
			}
		}
		s.Faceit = kept
	}
	for id, e := range s.Entries {
		if e.Status == leetify.StatusOK && now.Sub(e.FetchedAt) > MaxAge {
			s.Entries[id] = &Entry{Status: leetify.StatusError, FetchedAt: e.FetchedAt}
			continue
		}
		if e.Matches != nil && now.Sub(e.MatchesAt) > MaxAge {
			// O Entry pode ser o mesmo de um snapshot que já está sendo lido: troca por uma cópia.
			cp := *e
			cp.Matches = nil
			s.Entries[id] = &cp
		}
	}
}

func Load(path string, now time.Time) (*Snapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	if s.Entries == nil {
		s.Entries = map[string]*Entry{}
	}
	s.Expire(now)
	return &s, nil
}

func Save(path string, s *Snapshot) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

type Refresher struct {
	// Pros são os pros brasileiros do comparativo; sem lista, não busca nada.
	Pros []pros.Pro
	// Faceit lê a FACEIT Data API; sem chave, nada é buscado.
	Faceit *faceit.Client
	// InventoryGap é a pausa entre dois inventários lidos na comunidade da Steam.
	InventoryGap time.Duration
	Leetify      *leetify.Client
	Leetify2     *leetify.Client // segunda chave da mesma API; vazio lê só a primeira
	Steam        *steam.Client
	Allstar      *allstar.Client
	Friends      []friends.Friend
	CachePath    string
	Log          *slog.Logger

	mu   sync.Mutex
	last *Snapshot
	// over é a lista que SetFriends trocou com o processo no ar (quem entrou pela bot);
	// sem ela, vale Friends.
	over atomic.Pointer[[]friends.Friend]
}

// SetFriends troca a lista da matilha para as próximas buscas. Pode ser chamado de qualquer
// goroutine; a busca em andamento termina com a lista que pegou no começo.
func (r *Refresher) SetFriends(list []friends.Friend) {
	l := slices.Clone(list)
	r.over.Store(&l)
}

// friendList é a lista da matilha agora: a de SetFriends, ou Friends.
func (r *Refresher) friendList() []friends.Friend {
	if p := r.over.Load(); p != nil {
		return *p
	}
	return r.Friends
}

func (r *Refresher) LastUpdated() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last == nil {
		return time.Time{}
	}
	return r.last.UpdatedAt
}

// Current devolve o último snapshot, ou nil se ainda não houve nenhum.
func (r *Refresher) Current() *Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

func (r *Refresher) Seed(s *Snapshot) {
	r.mu.Lock()
	r.last = s
	r.mu.Unlock()
}

// Refresh busca todo mundo e devolve um snapshot novo; nunca altera o anterior.
func (r *Refresher) Refresh(ctx context.Context) *Snapshot {
	r.mu.Lock()
	prev := r.last
	r.mu.Unlock()
	if prev == nil {
		prev = &Snapshot{Entries: map[string]*Entry{}}
	}
	now := time.Now().UTC()
	list := r.friendList()
	next := &Snapshot{
		UpdatedAt:    now,
		Friends:      list,
		Entries:      make(map[string]*Entry, len(list)),
		Steam:        prev.Steam,
		SteamAt:      prev.SteamAt,
		SteamStats:   prev.SteamStats,
		SteamStatsAt: prev.SteamStatsAt,
		Games:        prev.Games,
		Playtime:     prev.Playtime,
		Inventory:    prev.Inventory,
		OppBans:      prev.OppBans,
		OppAim:       maps.Clone(prev.OppAim),
		Boards:       cloneBoards(prev.Boards),
		Faceit:       prev.Faceit,
		Pros:         prev.Pros,
		ProsFaceit:   prev.ProsFaceit,
		ProsAt:       prev.ProsAt,
		Clips:        keepClips(prev.Clips, list),
		ClipsAt:      prev.ClipsAt,
		Week:         keepWeek(prev.Week, list),
	}
	ids := make([]string, len(list))
	for i, f := range list {
		ids[i] = f.Steam64ID
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, 3)
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			e := r.fetchOne(ctx, id, prev.Entries[id], now)
			mu.Lock()
			next.Entries[id] = e
			mu.Unlock()
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		players, err := r.Steam.Summaries(ctx, ids)
		if err != nil {
			r.Log.Warn("steam falhou, mantendo nomes e avatares anteriores", "err", err)
		}
		if len(players) > 0 {
			merged := make(map[string]steam.Player, len(ids))
			for id, p := range prev.Steam {
				merged[id] = p
			}
			for id, p := range players {
				merged[id] = p
			}
			next.Steam, next.SteamAt = merged, now
		}
	}()
	if r.Allstar != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.pullClips(ctx, ids, now, next, &mu)
		}()
	}
	steamDue := now.Sub(prev.SteamStatsAt) >= SteamStatsEvery || len(prev.SteamStats) < len(ids)
	if steamDue {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, games := r.pullSteamStats(ctx, ids, prev.SteamStats, prev.Games, now); got != nil {
				mu.Lock()
				next.SteamStats, next.SteamStatsAt, next.Games = got, now, games
				next.Playtime = recordPlaytime(prev.Playtime, got, now)
				mu.Unlock()
			}
		}()
	}
	if r.Steam != nil && r.Steam.Key != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			inv := r.pullInventories(ctx, ids, prev.Inventory, now)
			mu.Lock()
			next.Inventory = inv
			mu.Unlock()
		}()
	}
	if r.Faceit != nil && r.Faceit.Key != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := r.pullFaceit(ctx, ids, prev.Faceit, now)
			mu.Lock()
			next.Faceit = got
			mu.Unlock()
		}()
	}
	wg.Wait()
	r.fillBoards(ctx, next)
	r.fillAim(ctx, next, now)
	if len(r.Pros) > 0 && (now.Sub(prev.ProsAt) >= ProsEvery || len(prev.Pros) < withSteam(r.Pros)) {
		next.Pros, next.ProsAt = r.pullPros(ctx, prev.Pros, now), now
	}
	if len(r.Pros) > 0 && r.Faceit != nil && r.Faceit.Key != "" {
		var ids []string
		for _, p := range r.Pros {
			if p.Steam != "" {
				ids = append(ids, p.Steam)
			}
		}
		next.ProsFaceit = r.pullFaceit(ctx, ids, prev.ProsFaceit, now)
	}
	if steamDue {
		next.OppBans = r.checkOppBans(ctx, next, prev.OppBans, now)
	}
	r.attachCompanions(ctx, next, prev)
	next.Expire(now)

	r.mu.Lock()
	r.last = next
	r.mu.Unlock()
	if r.CachePath != "" {
		if err := os.MkdirAll(filepath.Dir(r.CachePath), 0o700); err == nil {
			if err := Save(r.CachePath, next); err != nil {
				r.Log.Error("não consegui salvar o cache", "err", err)
			}
		}
	}
	return next
}

// SteamStatsEvery é o intervalo entre buscas de horas e carreira na Steam.
const SteamStatsEvery = time.Hour

// pullSteamStats busca os números da Steam e os jogos recentes de cada um, dois
// por vez. Quem falha fica com o que tinha antes. Devolve nil se nada veio.
func (r *Refresher) pullSteamStats(ctx context.Context, ids []string, prev map[string]steam.CS2, prevGames map[string][]steam.Game, now time.Time) (map[string]steam.CS2, map[string][]steam.Game) {
	out := make(map[string]steam.CS2, len(ids))
	games := make(map[string][]steam.Game, len(ids))
	for _, id := range ids {
		if c, ok := prev[id]; ok {
			out[id] = c
		}
		if g, ok := prevGames[id]; ok {
			games[id] = g
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 2)
	got := 0
	for _, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			c, err := r.Steam.Stats(ctx, id, now)
			if err != nil {
				return
			}
			g, gerr := r.Steam.RecentGames(ctx, id)
			mu.Lock()
			out[id] = c
			if gerr == nil {
				games[id] = g
			}
			got++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if bans, err := r.Steam.Bans(ctx, ids); err == nil {
		for id, b := range bans {
			if c, ok := out[id]; ok {
				c.VACBans, c.GameBan = b.VAC, b.Game
				out[id] = c
			}
		}
	}
	if got == 0 {
		r.Log.Warn("steam não devolveu horas nem carreira de ninguém, mantendo as anteriores")
		return nil, nil
	}
	return out, games
}

var brt = time.FixedZone("BRT", -3*60*60)

// recordPlaytime guarda os minutos totais de hoje e mantém 120 dias.
func recordPlaytime(prev map[string][]DayMinutes, stats map[string]steam.CS2, now time.Time) map[string][]DayMinutes {
	day := now.In(brt).Format("2006-01-02")
	out := make(map[string][]DayMinutes, len(stats))
	for id, c := range stats {
		list := slices.Clone(prev[id])
		if !c.HasTime {
			if len(list) > 0 {
				out[id] = list
			}
			continue
		}
		if n := len(list); n > 0 && list[n-1].Day == day {
			list[n-1].Min = c.Minutes
		} else {
			list = append(list, DayMinutes{Day: day, Min: c.Minutes})
		}
		if len(list) > 120 {
			list = list[len(list)-120:]
		}
		out[id] = list
	}
	return out
}

// boardCap é quantas partidas completas buscamos por ciclo. O resto fica para o próximo.
const boardCap = 8

// boardVer sobe quando a partida completa passa a guardar mais coisa para a comparação.
const boardVer = 2

func cloneBoards(in map[string]MatchBoard) map[string]MatchBoard {
	out := make(map[string]MatchBoard, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// fillBoards busca a partida inteira no Leetify para as mais novas que ainda não temos,
// e anota os adversários na linha de cada um para o aviso de ban.
func (r *Refresher) fillBoards(ctx context.Context, s *Snapshot) {
	if s.Boards == nil {
		s.Boards = map[string]MatchBoard{}
	}
	live := map[string]bool{}
	type cand struct {
		id string
		at time.Time
	}
	var list []cand
	seen := map[string]time.Time{}
	for _, e := range s.Entries {
		if e == nil {
			continue
		}
		for _, m := range e.Matches {
			live[m.ID] = true
			if t, ok := seen[m.ID]; !ok || m.FinishedAt.After(t) {
				seen[m.ID] = m.FinishedAt
			}
		}
	}
	for id := range s.Boards {
		if !live[id] {
			delete(s.Boards, id)
		}
	}
	if r.Leetify == nil {
		return
	}
	for id, at := range seen {
		if !MatchIDPattern.MatchString(id) {
			continue
		}
		if old, ok := s.Boards[id]; ok && old.Ver >= boardVer {
			continue
		}
		list = append(list, cand{id, at})
	}
	slices.SortFunc(list, func(a, b cand) int { return b.at.Compare(a.at) })
	if len(list) > boardCap {
		list = list[:boardCap]
	}
	for _, c := range list {
		m, _, err := r.Leetify.Match(ctx, c.id)
		if err != nil || m == nil || len(m.Stats) == 0 {
			if err != nil {
				r.Log.Warn("partida completa não veio", "id", c.id, "err", err)
			}
			continue
		}
		if m.ID == "" {
			m.ID = c.id
		}
		b := boardFrom(*m)
		s.Boards[b.ID] = b
		applyBoard(s, b)
	}
}

func boardFrom(m leetify.Match) MatchBoard {
	t, _ := time.Parse(time.RFC3339, m.FinishedAt)
	b := MatchBoard{ID: m.ID, Map: m.MapName, DataSource: m.DataSource, FinishedAt: t, Banned: m.HasBannedPlayer, Ver: boardVer}
	for _, ts := range m.TeamScores {
		b.Scores = append(b.Scores, BoardScore{Team: int(ts.TeamNumber), Score: int(ts.Score)})
	}
	for _, s := range m.Stats {
		if s.Steam64ID == "" {
			continue
		}
		b.Players = append(b.Players, BoardPlayer{
			ID: s.Steam64ID, Name: s.Name, Team: int(s.InitialTeamNumber),
			Kills: int(s.TotalKills), Deaths: int(s.TotalDeaths), Assists: int(s.TotalAssists),
			HSKills: int(s.TotalHSKills), Rounds: int(s.RoundsCount), Damage: int(s.TotalDamage),
			Multi3k: int(s.Multi3k), Multi4k: int(s.Multi4k), Multi5k: int(s.Multi5k), Rating: s.LeetifyRating,
			CTRating: s.CTLeetifyRating, TRating: s.TLeetifyRating, FlashFoe: int(s.FlashbangHitFoe),
			TradeKills: int(s.TradeKillsSucceed), TradeOpp: int(s.TradeKillOpportunities),
			Accuracy: s.AccuracyEnemySpotted, Preaim: s.Preaim, Reaction: s.ReactionTime,
		})
	}
	return b
}

// applyBoard copia os adversários para a linha de quem já está no cache.
// O nome fica o da partida, não o da Steam de agora.
func applyBoard(s *Snapshot, b MatchBoard) {
	teamOf := map[string]int{}
	for _, p := range b.Players {
		teamOf[p.ID] = p.Team
	}
	for id, e := range s.Entries {
		if e == nil {
			continue
		}
		mine, ok := teamOf[id]
		if !ok {
			continue
		}
		var opp []Opp
		for _, p := range b.Players {
			if p.Team != mine {
				opp = append(opp, Opp{ID: p.ID, Name: p.Name})
			}
		}
		for i := range e.Matches {
			if e.Matches[i].ID == b.ID {
				e.Matches[i].Opp = opp
			}
		}
	}
}

// aimCap é quantos perfis de fora da lista lemos por ciclo para a regra de Aim do cheater.
// Roda depois dos amigos e das partidas completas; o que passar fica para o próximo ciclo.
const aimCap = 10

// aimWindow é o que conta como partida nova para a regra de Aim: só elas têm o perfil lido.
const aimWindow = 24 * time.Hour

// CheatPool diz quem da partida passa pela detecção de cheater: quem não é da matilha (member) e
// joga no time adversário. Quem joga do lado da matilha nunca é suspeito, convidado incluído. Com
// gente da matilha nos dois times a partida é mix e ninguém passa; sem ninguém da matilha no board
// não dá para saber o lado, e também ninguém passa.
func CheatPool(b MatchBoard, member func(id string) bool) func(BoardPlayer) bool {
	pack := map[int]bool{}
	for _, p := range b.Players {
		if p.ID != "" && member(p.ID) {
			pack[p.Team] = true
		}
	}
	if len(pack) != 1 {
		return func(BoardPlayer) bool { return false }
	}
	return func(p BoardPlayer) bool { return p.ID != "" && !member(p.ID) && !pack[p.Team] }
}

// fillAim lê a nota de Aim do perfil de quem não está na lista, nas partidas novas que já têm
// board, uma vez por steam64 (OppAim) e no máximo aimCap por ciclo, das partidas mais novas
// para as mais velhas. Erro de rede ou de limite fica para o próximo ciclo.
func (r *Refresher) fillAim(ctx context.Context, s *Snapshot, now time.Time) {
	if r.Leetify == nil || len(s.Boards) == 0 {
		return
	}
	list := s.Friends
	members := make(map[string]bool, len(list))
	for _, f := range list {
		members[f.Steam64ID] = true
	}
	member := func(id string) bool { return members[id] }
	// Só o adversário da matilha passa pela detecção (CheatPool): o perfil de quem jogou do nosso
	// lado, ou de quem jogou um mix, não precisa ser lido.
	pendingIn := func(b MatchBoard) func(BoardPlayer) bool {
		pool := CheatPool(b, member)
		return func(p BoardPlayer) bool { return !p.AimRead && pool(p) }
	}
	var ids []string
	for id, b := range s.Boards {
		if now.Sub(b.FinishedAt) <= aimWindow && slices.ContainsFunc(b.Players, pendingIn(b)) {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(s.Boards[b].FinishedAt.Compare(s.Boards[a].FinishedAt), strings.Compare(a, b))
	})
	if s.OppAim == nil {
		s.OppAim = map[string]OppAim{}
	}
	budget := aimCap
	for _, id := range ids {
		b := s.Boards[id]
		pending := pendingIn(b)
		cloned := false
		for i, p := range b.Players {
			if !pending(p) {
				continue
			}
			a, ok := s.OppAim[p.ID]
			if !ok || now.Sub(a.At) > MaxAge {
				if budget == 0 || ctx.Err() != nil {
					continue
				}
				budget--
				if a, ok = r.readAim(ctx, p.ID, now); !ok {
					continue
				}
				s.OppAim[p.ID] = a
			}
			// O board pode ser o mesmo do snapshot anterior, que ainda está sendo lido: mexe numa cópia.
			if !cloned {
				b.Players, cloned = slices.Clone(b.Players), true
			}
			b.Players[i].AimFlag = a.Aim != nil && !math.IsNaN(*a.Aim) && *a.Aim >= CheatAim
			b.Players[i].AimRead = true
		}
		if cloned {
			s.Boards[id] = b
		}
	}
}

// readAim lê o perfil de uma pessoa de fora da lista, numa chave só. Privado ou 404 é sem nota.
func (r *Refresher) readAim(ctx context.Context, id string, now time.Time) (OppAim, bool) {
	p, _, err := r.Leetify.Profile(ctx, id)
	switch {
	case errors.Is(err, leetify.ErrNotFound):
		return OppAim{At: now}, true
	case err != nil:
		r.Log.Warn("perfil de fora da lista não veio", "id", id, "err", err)
		return OppAim{}, false
	case p == nil || p.PrivacyMode != "public":
		return OppAim{At: now}, true
	}
	return OppAim{Aim: p.Rating.Aim, At: now}, true
}

// ProsEvery é o intervalo entre buscas dos pros no Leetify. Fica abaixo das 8 horas
// que as diretrizes do Leetify permitem guardar.
const ProsEvery = 6 * time.Hour

// withSteam conta os pros com Steam64.
func withSteam(ps []pros.Pro) int {
	n := 0
	for _, p := range ps {
		if p.Steam != "" {
			n++
		}
	}
	return n
}

// pullPros busca no Leetify perfil e partidas de cada pro, um de cada vez.
func (r *Refresher) pullPros(ctx context.Context, prev map[string]*Entry, now time.Time) map[string]*Entry {
	out := make(map[string]*Entry, len(r.Pros))
	for _, p := range r.Pros {
		if ctx.Err() != nil {
			break
		}
		if p.Steam == "" {
			continue
		}
		out[p.Steam] = r.fetchOne(ctx, p.Steam, prev[p.Steam], now)
	}
	return out
}

// FaceitEvery é o intervalo mínimo entre duas leituras da mesma pessoa na FACEIT.
const FaceitEvery = time.Hour

// pullFaceit relê na FACEIT quem venceu ou passou de FaceitEvery, dois por vez.
// Quem não tem FACEIT fica marcado (sem ID) por um dia, para não perguntar toda hora.
func (r *Refresher) pullFaceit(ctx context.Context, ids []string, prev map[string]faceit.Player, now time.Time) map[string]faceit.Player {
	out := make(map[string]faceit.Player, len(ids))
	var due []string
	for _, id := range ids {
		p, ok := prev[id]
		if ok && p.Fresh(now) && now.Sub(p.FetchedAt) < FaceitEvery {
			out[id] = p
			continue
		}
		if ok && p.ID == "" && p.Fresh(now) {
			out[id] = p
			continue
		}
		due = append(due, id)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 2)
	for _, id := range due {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			p, err := r.Faceit.BySteam(ctx, id, now)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, faceit.ErrNotFound):
				out[id] = faceit.Player{FetchedAt: now, Expires: now.Add(24 * time.Hour)}
			case err != nil:
				if old, ok := prev[id]; ok && old.Fresh(now) {
					out[id] = old
				}
			default:
				out[id] = p
			}
		}()
	}
	wg.Wait()
	return out
}

// InventoryEvery é de quanto em quanto tempo cada inventário é relido.
const InventoryEvery = 24 * time.Hour

// pullInventories relê até 6 inventários vencidos por busca, um a cada 2 segundos,
// para não tomar limite da comunidade da Steam.
func (r *Refresher) pullInventories(ctx context.Context, ids []string, prev map[string]steam.Inventory, now time.Time) map[string]steam.Inventory {
	out := make(map[string]steam.Inventory, len(ids))
	for id, inv := range prev {
		out[id] = inv
	}
	var due []string
	for _, id := range ids {
		if inv, ok := prev[id]; !ok || now.Sub(inv.At) >= InventoryEvery || inv.V < steam.InventoryVersion {
			due = append(due, id)
		}
	}
	for i, id := range due {
		if i == 6 {
			break
		}
		if i > 0 {
			select {
			case <-ctx.Done():
				return out
			case <-time.After(r.InventoryGap):
			}
		}
		inv, err := r.Steam.Inventory(ctx, id, now)
		if err != nil {
			r.Log.Info("inventário não veio", "steam", id, "err", err)
			if strings.Contains(err.Error(), "429") {
				break
			}
			continue
		}
		out[id] = inv
	}
	return out
}

// OppWindow é até quantos dias depois da partida um ban de adversário conta.
const OppWindow = 60 * 24 * time.Hour

// checkOppBans confere ban de quem jogou contra a matilha nos últimos 60 dias.
func (r *Refresher) checkOppBans(ctx context.Context, s *Snapshot, prev map[string]OppBan, now time.Time) map[string]OppBan {
	friends := map[string]bool{}
	for _, f := range s.Friends {
		friends[f.Steam64ID] = true
	}
	names := map[string]string{}
	for _, e := range s.Entries {
		if e == nil {
			continue
		}
		for _, m := range e.Matches {
			if now.Sub(m.FinishedAt) > OppWindow {
				continue
			}
			for _, o := range m.Opp {
				if !friends[o.ID] {
					names[o.ID] = o.Name
				}
			}
		}
	}
	out := map[string]OppBan{}
	for id, b := range prev {
		if _, ok := names[id]; ok {
			out[id] = b
		}
	}
	if len(names) == 0 {
		return out
	}
	ids := make([]string, 0, len(names))
	for id := range names {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	bans, err := r.Steam.Bans(ctx, ids)
	if err != nil {
		r.Log.Warn("ban dos adversários não veio", "err", err)
		return out
	}
	for id, b := range bans {
		if !b.Any() {
			delete(out, id)
			continue
		}
		ob := OppBan{Ban: b, Name: names[id], CheckedAt: now}
		ob.BannedAt = now.Add(-time.Duration(b.Days) * 24 * time.Hour).Truncate(24 * time.Hour)
		if old, ok := out[id]; ok && old.VAC == b.VAC && old.Game == b.Game {
			ob.BannedAt = old.BannedAt
		}
		out[id] = ob
	}
	return out
}

// Presence relê só nome, avatar e jogo aberto de todo mundo, numa chamada.
// Devolve o snapshot novo e se alguém abriu ou fechou o CS2 ou entrou em lobby.
func (r *Refresher) Presence(ctx context.Context) (*Snapshot, bool) {
	r.mu.Lock()
	last := r.last
	r.mu.Unlock()
	if last == nil || r.Steam == nil {
		return nil, false
	}
	list := r.friendList()
	ids := make([]string, len(list))
	for i, f := range list {
		ids[i] = f.Steam64ID
	}
	players, err := r.Steam.Summaries(ctx, ids)
	if err != nil || len(players) == 0 {
		return nil, false
	}
	changed := false
	merged := make(map[string]steam.Player, len(last.Steam))
	for id, p := range last.Steam {
		merged[id] = p
	}
	for id, p := range players {
		old := merged[id]
		if old.PlayingCS() != p.PlayingCS() || old.LobbySteamID != p.LobbySteamID {
			changed = true
		}
		merged[id] = p
	}
	next := *last
	next.Steam, next.SteamAt = merged, time.Now().UTC()
	r.mu.Lock()
	if r.last == last {
		r.last = &next
	}
	r.mu.Unlock()
	return &next, changed
}

// ClipsDue é verdade quando ainda não há clips, falta o clip da semana, ou a última busca já passou do intervalo.
func (r *Refresher) ClipsDue(every time.Duration) bool {
	if r.Allstar == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last == nil || r.last.ClipsAt.IsZero() || r.last.Week == nil || len(r.last.Week.Latest) == 0 {
		return true
	}
	return time.Since(r.last.ClipsAt) >= every
}

// RefreshClips atualiza só os clips e grava o cache. Em falha devolve nil e deixa o anterior.
func (r *Refresher) RefreshClips(ctx context.Context) *Snapshot {
	if r.Allstar == nil {
		return nil
	}
	r.mu.Lock()
	prev := r.last
	r.mu.Unlock()
	if prev == nil {
		prev = &Snapshot{Entries: map[string]*Entry{}}
	}
	list := r.friendList()
	ids := make([]string, len(list))
	for i, f := range list {
		ids[i] = f.Steam64ID
	}
	now := time.Now().UTC()
	cp := *prev
	cp.Friends = list
	cp.Clips = keepClips(prev.Clips, list)
	cp.Week = keepWeek(prev.Week, list)
	r.pullClips(ctx, ids, now, &cp, &r.mu)
	r.mu.Lock()
	r.last = &cp
	r.mu.Unlock()
	if r.CachePath != "" {
		if err := os.MkdirAll(filepath.Dir(r.CachePath), 0o700); err == nil {
			if err := Save(r.CachePath, &cp); err != nil {
				r.Log.Error("não consegui salvar o cache", "err", err)
			}
		}
	}
	return &cp
}

func (r *Refresher) pullClips(ctx context.Context, ids []string, now time.Time, dest *Snapshot, mu *sync.Mutex) {
	if r.Allstar == nil {
		return
	}
	clips, err := r.Allstar.Best(ctx, ids)
	memes, merr := r.Allstar.Meme(ctx, ids)
	week, werr := r.Allstar.Week(ctx, ids, now)
	if err != nil {
		r.Log.Warn("allstar falhou, mantendo os clips anteriores", "err", err)
	}
	if merr != nil {
		r.Log.Warn("allstar não trouxe os clips de meme", "err", merr)
	}
	if werr != nil {
		r.Log.Warn("allstar não trouxe o clip da semana", "err", werr)
	}
	mu.Lock()
	defer mu.Unlock()
	if err == nil {
		dest.Clips, dest.ClipsAt = allstar.WithMemes(clips, memes), now
	}
	if werr == nil {
		dest.Week = week
	}
}

func keepClips(in []allstar.Clip, list []friends.Friend) []allstar.Clip {
	allow := map[string]struct{}{}
	for _, f := range list {
		allow[f.Steam64ID] = struct{}{}
	}
	return allstar.Select(in, allow)
}

func keepWeek(w *allstar.Week, list []friends.Friend) *allstar.Week {
	if w == nil {
		return nil
	}
	for _, f := range list {
		if f.Steam64ID == w.Clip.SteamID {
			return w
		}
	}
	return nil
}

func (r *Refresher) fetchOne(ctx context.Context, id string, prev *Entry, now time.Time) *Entry {
	fresh := func(t time.Time) bool { return !t.IsZero() && now.Sub(t) <= MaxAge }

	p, at, err := r.profile(ctx, id)
	switch {
	case errors.Is(err, leetify.ErrNotFound):
		return &Entry{Status: leetify.StatusNotFound, FetchedAt: now}
	case err != nil:
		r.Log.Warn("leetify perfil falhou", "id", id, "err", err)
		if prev != nil && prev.Status == leetify.StatusOK && fresh(prev.FetchedAt) {
			return prev
		}
		return &Entry{Status: leetify.StatusError, FetchedAt: now}
	case p.PrivacyMode != "public":
		return &Entry{Status: leetify.StatusPrivate, FetchedAt: now}
	}

	e := &Entry{Status: leetify.StatusOK, Profile: p, FetchedAt: at}
	outcomes := make(map[string]string, len(p.RecentMatches))
	for _, m := range p.RecentMatches {
		outcomes[m.ID] = m.Outcome
	}
	ms, mat, err := r.matches(ctx, id)
	switch {
	case err == nil:
		e.Matches, e.MatchesAt = Trim(ms, id, outcomes), mat
	case prev != nil && fresh(prev.MatchesAt):
		r.Log.Warn("leetify partidas falhou, usando cache", "id", id, "err", err)
		e.Matches, e.MatchesAt = prev.Matches, prev.MatchesAt
	default:
		r.Log.Warn("leetify partidas falhou", "id", id, "err", err)
	}
	return e
}

type read[T any] struct {
	v   T
	at  time.Time
	err error
}

// profile lê as duas chaves em paralelo. As duas respostas viram uma mediana.
// Se uma falha, fica a que respondeu.
func (r *Refresher) profile(ctx context.Context, id string) (*leetify.Profile, time.Time, error) {
	if r.Leetify2 == nil {
		return r.Leetify.Profile(ctx, id)
	}
	var a, b read[*leetify.Profile]
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		a.v, a.at, a.err = r.Leetify.Profile(ctx, id)
	}()
	go func() {
		defer wg.Done()
		b.v, b.at, b.err = r.Leetify2.Profile(ctx, id)
	}()
	wg.Wait()
	return join(a, b, leetify.MergeProfiles)
}

func (r *Refresher) matches(ctx context.Context, id string) ([]leetify.Match, time.Time, error) {
	if r.Leetify2 == nil {
		return r.Leetify.Matches(ctx, id)
	}
	var a, b read[[]leetify.Match]
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		a.v, a.at, a.err = r.Leetify.Matches(ctx, id)
	}()
	go func() {
		defer wg.Done()
		b.v, b.at, b.err = r.Leetify2.Matches(ctx, id)
	}()
	wg.Wait()
	return join(a, b, leetify.MergeMatches)
}

func join[T any](a, b read[T], merge func(T, T) T) (T, time.Time, error) {
	var zero T
	switch {
	case a.err == nil && b.err == nil:
		at := a.at
		if b.at.After(at) {
			at = b.at
		}
		return merge(a.v, b.v), at, nil
	case a.err == nil:
		return a.v, a.at, nil
	case b.err == nil:
		return b.v, b.at, nil
	case errors.Is(a.err, leetify.ErrNotFound) && errors.Is(b.err, leetify.ErrNotFound):
		return zero, time.Time{}, leetify.ErrNotFound
	case a.err != nil:
		return zero, time.Time{}, a.err
	default:
		return zero, time.Time{}, b.err
	}
}

const (
	ownerName    = "Zuza"
	companionMin = 3
	companionMax = 8
)

var steam64ID = regexp.MustCompile(`^7656119\d{10}$`)

type companion struct {
	id string
	n  float64
}

// pickCompanions lê recent_teammates do perfil do Zuza. A Steam não publica
// "com quem você joga"; o Leetify já conta as partidas recentes juntos, e a
// Steam entra depois para nome e foto. Quem já está na lista, quem jogou
// menos de companionMin vezes e o que passa de companionMax fica de fora.
func pickCompanions(list []friends.Friend, entries map[string]*Entry) []companion {
	known := map[string]bool{}
	owner := ""
	for _, f := range list {
		known[f.Steam64ID] = true
		if strings.EqualFold(strings.TrimSpace(f.Nome), ownerName) {
			owner = f.Steam64ID
		}
	}
	if owner == "" {
		return nil
	}
	e := entries[owner]
	if e == nil || e.Profile == nil {
		return nil
	}
	var out []companion
	for _, t := range e.Profile.RecentTeammates {
		if known[t.Steam64ID] || !steam64ID.MatchString(t.Steam64ID) || t.RecentMatchesCount < companionMin {
			continue
		}
		out = append(out, companion{t.Steam64ID, t.RecentMatchesCount})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].n != out[j].n {
			return out[i].n > out[j].n
		}
		return out[i].id < out[j].id
	})
	if len(out) > companionMax {
		out = out[:companionMax]
	}
	return out
}

func (r *Refresher) attachCompanions(ctx context.Context, next, prev *Snapshot) {
	picks := pickCompanions(next.Friends, next.Entries)
	if len(picks) == 0 {
		return
	}
	ids := make([]string, len(picks))
	for i, p := range picks {
		ids[i] = p.id
		var old *Entry
		if prev != nil {
			old = prev.Entries[p.id]
		}
		next.Entries[p.id] = r.fetchOne(ctx, p.id, old, next.UpdatedAt)
	}
	players, err := r.Steam.Summaries(ctx, ids)
	if err != nil {
		r.Log.Warn("steam dos companheiros falhou", "err", err)
	}
	if next.Steam == nil {
		next.Steam = map[string]steam.Player{}
	}
	for id, p := range players {
		next.Steam[id] = p
	}
	for _, p := range picks {
		name := "Sem nome na Steam"
		if sp, ok := next.Steam[p.id]; ok && strings.TrimSpace(sp.PersonaName) != "" {
			name = sp.PersonaName
		}
		if botName(name) {
			delete(next.Entries, p.id)
			delete(next.Steam, p.id)
			continue
		}
		next.Companions = append(next.Companions, friends.Friend{
			Nome: name, Steam64ID: p.id, Partidas: int(p.n),
		})
	}
}

var botWord = regexp.MustCompile(`(?i)(^|[^a-z])bot([^a-z]|$)`)

// botName pega "cs bot" e também apelido camelCase tipo MiiBot.
// "Abbot" e "Both" ficam, porque o b não está separado nem em maiúscula.
func botName(name string) bool {
	if botWord.MatchString(name) {
		return true
	}
	n := strings.TrimSpace(name)
	if len(n) < 4 || !strings.EqualFold(n[len(n)-3:], "bot") {
		return false
	}
	b := n[len(n)-3]
	return b >= 'A' && b <= 'Z'
}

// Trim reduz cada partida à linha do jogador, mais nova primeiro.
// O /matches só traz a linha de quem foi consultado; quem jogou junto sai do cruzamento por ID.
func Trim(ms []leetify.Match, id string, outcomes map[string]string) []PlayerMatch {
	out := make([]PlayerMatch, 0, len(ms))
	for _, m := range ms {
		var me *leetify.MatchPlayerStats
		for i := range m.Stats {
			if m.Stats[i].Steam64ID == id {
				me = &m.Stats[i]
				break
			}
		}
		if me == nil {
			continue
		}
		t, err := time.Parse(time.RFC3339, m.FinishedAt)
		if err != nil {
			continue
		}
		pm := PlayerMatch{
			ID: m.ID, FinishedAt: t, Map: m.MapName, DataSource: m.DataSource, Banned: m.HasBannedPlayer,
			Kills: int(me.TotalKills), Deaths: int(me.TotalDeaths), Assists: int(me.TotalAssists),
			HSKills: int(me.TotalHSKills), Rounds: int(me.RoundsCount), Damage: int(me.TotalDamage),
			Shots: int(me.ShotsFired),
			MVPs:  int(me.MVPs), Multi1k: int(me.Multi1k), Multi2k: int(me.Multi2k), Multi3k: int(me.Multi3k), Multi4k: int(me.Multi4k), Multi5k: int(me.Multi5k),
			Rating: me.LeetifyRating, DPR: me.DPR,
			FlashThrown: int(me.FlashbangThrown), FlashFoe: int(me.FlashbangHitFoe), FlashFriend: int(me.FlashbangHitFriend),

			Full: true, Preaim: me.Preaim, ReactionTime: me.ReactionTime, Accuracy: me.Accuracy,
			AccuracySpot: me.AccuracyEnemySpotted, AccuracyHead: me.AccuracyHead, SprayAccuracy: me.SprayAccuracy,
			CounterStrafe: me.CounterStrafingShotsGoodRatio, UtilityOnDeath: me.UtilityOnDeathAvg,
			HEFoes: me.HEFoesDamageAvg, HEFriends: me.HEFriendsDamageAvg, FlashDuration: me.FlashbangHitFoeAvgDuration,
			Survived: me.RoundsSurvivedPercentage, CTRating: me.CTLeetifyRating, TRating: me.TLeetifyRating,
			HEThrown: int(me.HEThrown), MolotovThrown: int(me.MolotovThrown), SmokeThrown: int(me.SmokeThrown),
			FlashKills: int(me.FlashbangLeadingToKill), FlashAssists: int(me.FlashAssist),
			RoundsWon: int(me.RoundsWon), RoundsLost: int(me.RoundsLost),
			TradeKillOpp: int(me.TradeKillOpportunities), TradeKills: int(me.TradeKillsSucceed),
			TradedDeathOpp: int(me.TradedDeathOpportunities), TradedDeaths: int(me.TradedDeathsSucceed),
		}
		for _, o := range m.Stats {
			if o.InitialTeamNumber != me.InitialTeamNumber && o.Steam64ID != "" {
				pm.Opp = append(pm.Opp, Opp{ID: o.Steam64ID, Name: o.Name})
			}
		}
		for _, ts := range m.TeamScores {
			if ts.TeamNumber == me.InitialTeamNumber {
				pm.MyScore = int(ts.Score)
			} else {
				pm.TheirScore = int(ts.Score)
			}
		}
		switch o := outcomes[m.ID]; o {
		case "win", "loss", "tie":
			pm.Outcome = o
		default:
			switch {
			case pm.MyScore > pm.TheirScore:
				pm.Outcome = "win"
			case pm.MyScore < pm.TheirScore:
				pm.Outcome = "loss"
			default:
				pm.Outcome = "tie"
			}
		}
		out = append(out, pm)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FinishedAt.After(out[j].FinishedAt) })
	return out
}
