package store

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/friends"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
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
	Clips        []allstar.Clip       `json:"clips,omitempty"`
	ClipsAt      time.Time            `json:"clips_at,omitempty"`
	Week         *allstar.Week        `json:"week,omitempty"`
	// Cheaters são as partidas que a matilha marcou como "tinha cheater". Vem de marks.go
	// na hora de montar a view, e não vai para o cache em disco.
	Cheaters map[string]Mark `json:"-"`
}

// Expire apaga o que passou de MaxAge, como pedem as diretrizes do Leetify.
func (s *Snapshot) Expire(now time.Time) {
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
	Leetify   *leetify.Client
	Leetify2  *leetify.Client // segunda chave da mesma API; vazio lê só a primeira
	Steam     *steam.Client
	Allstar   *allstar.Client
	Friends   []friends.Friend
	CachePath string
	Log       *slog.Logger

	mu   sync.Mutex
	last *Snapshot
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
	next := &Snapshot{
		UpdatedAt:    now,
		Friends:      r.Friends,
		Entries:      make(map[string]*Entry, len(r.Friends)),
		Steam:        prev.Steam,
		SteamAt:      prev.SteamAt,
		SteamStats:   prev.SteamStats,
		SteamStatsAt: prev.SteamStatsAt,
		Clips:        keepClips(prev.Clips, r.Friends),
		ClipsAt:      prev.ClipsAt,
		Week:         keepWeek(prev.Week, r.Friends),
	}
	ids := make([]string, len(r.Friends))
	for i, f := range r.Friends {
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
	if now.Sub(prev.SteamStatsAt) >= SteamStatsEvery || len(prev.SteamStats) < len(ids) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := r.pullSteamStats(ctx, ids, prev.SteamStats, now); got != nil {
				mu.Lock()
				next.SteamStats, next.SteamStatsAt = got, now
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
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

// pullSteamStats busca os números da Steam de cada um, dois por vez. Quem falha
// fica com o que tinha antes. Devolve nil se nada veio.
func (r *Refresher) pullSteamStats(ctx context.Context, ids []string, prev map[string]steam.CS2, now time.Time) map[string]steam.CS2 {
	out := make(map[string]steam.CS2, len(ids))
	for _, id := range ids {
		if c, ok := prev[id]; ok {
			out[id] = c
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
			mu.Lock()
			out[id] = c
			got++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if bans, err := r.Steam.Bans(ctx, ids); err == nil {
		for id, b := range bans {
			if c, ok := out[id]; ok {
				c.VACBans, c.GameBan = b[0], b[1]
				out[id] = c
			}
		}
	}
	if got == 0 {
		r.Log.Warn("steam não devolveu horas nem carreira de ninguém, mantendo as anteriores")
		return nil
	}
	return out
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
	ids := make([]string, len(r.Friends))
	for i, f := range r.Friends {
		ids[i] = f.Steam64ID
	}
	now := time.Now().UTC()
	cp := *prev
	cp.Friends = r.Friends
	cp.Clips = keepClips(prev.Clips, r.Friends)
	cp.Week = keepWeek(prev.Week, r.Friends)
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
			MVPs: int(me.MVPs), Multi1k: int(me.Multi1k), Multi2k: int(me.Multi2k), Multi3k: int(me.Multi3k), Multi4k: int(me.Multi4k), Multi5k: int(me.Multi5k),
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
