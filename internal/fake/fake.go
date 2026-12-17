// Package fake sobe um Leetify e uma Steam de mentira para os testes.
// Os dados são inventados: nenhum dado real de jogador entra no repositório.
package fake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/friends"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/steam"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

const (
	Key      = "chave-de-teste"
	SteamKey = "steam-de-teste"
)

func ID(n int) string { return fmt.Sprintf("765611980000000%02d", n) }

func p(v float64) *float64 { return &v }

type Player struct {
	Friend  friends.Friend
	Profile *leetify.Profile
	Matches []leetify.Match
	Status  int // 0 = 200; senão, devolve esse status
}

type World struct {
	mu      sync.Mutex
	Players map[string]*Player
	Order   []string
	// FailOnce faz a próxima chamada deste ID responder 429 uma vez.
	FailOnce map[string]bool
	Calls    atomic.Int64
	BadKey   atomic.Int64
}

func (w *World) Friends() []friends.Friend {
	out := make([]friends.Friend, 0, len(w.Order))
	for _, id := range w.Order {
		out = append(out, w.Players[id].Friend)
	}
	return out
}

func (w *World) FriendsJSON() []byte {
	raw, _ := json.Marshal(w.Friends())
	return raw
}

// Mutate troca dados no meio do teste com o lock certo.
func (w *World) Mutate(f func(w *World)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f(w)
}

type Game struct {
	ID     string
	Map    string
	Source string
	Ago    time.Duration
	Mine   int
	Them   int
	Team   []int // jogadores no time 2
	Enemy  []int // jogadores no time 3
	Kills  map[int]int
	Aces   map[int]int
	Banned bool // o Leetify avisa que a partida teve jogador banido
}

// New monta 8 amigos: 5 com perfil público, 1 privado, 2 sem conta no Leetify.
// Os amigos 1 e 2 jogam juntos 6 vezes (5 vitórias); o 4 esteve do outro lado numa delas.
func New(now time.Time) *World {
	w := &World{Players: map[string]*Player{}, FailOnce: map[string]bool{}}
	names := []string{"Alfa", "Bravo", "Charlie", "Delta", "Eco", "Foxtrot", "Golf", "Hotel"}
	for i, n := range names {
		id := ID(i + 1)
		w.Order = append(w.Order, id)
		w.Players[id] = &Player{Friend: friends.Friend{Nome: n, Steam64ID: id}}
	}
	prof := func(n int, premier, aim, pos, util, lr float64, winrate float64) *leetify.Profile {
		return &leetify.Profile{
			PrivacyMode: "public", Name: names[n-1], Steam64ID: ID(n), TotalMatches: 500, Winrate: p(winrate),
			Ranks: leetify.Ranks{Leetify: p(lr), Premier: p(premier), FaceitElo: p(1500 + premier/100),
				Competitive: []leetify.MapRank{{MapName: "de_mirage", Rank: float64(10 + n)}}},
			Rating: leetify.Rating{CTLeetify: p(0.02 + 0.001*float64(n)), TLeetify: p(0.03 - 0.004*float64(n)), Aim: p(aim), Positioning: p(pos), Utility: p(util), Clutch: p(0.1 * float64(n)), Opening: p(-0.01 * float64(n))},
			Stats: leetify.Stats{AccuracyHead: p(20 + float64(n)), ReactionTimeMs: p(600 - 10*float64(n)), Preaim: p(12 - float64(n)),
				SprayAccuracy: p(40), CounterStrafingGoodShotsRatio: p(80), FlashbangThrown: p(5), FlashbangHitFoePerFlashbang: p(0.5),
				FlashbangHitFriendPerFlashbang: p(0.1 * float64(n)), FlashbangLeadingToKill: p(4), HEFoesDamageAvg: p(7),
				TradeKillsSuccessPercentage: p(45), AccuracyEnemySpotted: p(30 + float64(n)), HEFriendsDamageAvg: p(0.5 + 0.1*float64(n)),
				FlashbangHitFoeAvgDuration: p(2.5 + 0.1*float64(n)), UtilityOnDeathAvg: p(100 + 10*float64(n)),
				CTOpeningDuelSuccessPercentage: p(40 + float64(n)), TOpeningDuelSuccessPercentage: p(45 + float64(n)),
				CTOpeningAggressionSuccessRate: p(35 + float64(n)), TOpeningAggressionSuccessRate: p(42 + float64(n)),
				TradedDeathsSuccessPercentage: p(50 - float64(n)), TradeKillOpportunitiesPerRound: p(0.3 + 0.01*float64(n))},
		}
	}
	w.Players[ID(1)].Profile = prof(1, 21500, 88, 70, 60, 3.1, 0.58)
	w.Players[ID(2)].Profile = prof(2, 18200, 75, 62, 55, 1.2, 0.52)
	w.Players[ID(3)].Profile = prof(3, 9800, 60, 50, 45, -0.5, 0.47)
	w.Players[ID(4)].Profile = prof(4, 15100, 70, 55, 50, 0.4, 0.50)
	w.Players[ID(5)].Profile = prof(5, 0, 50, 40, 40, -1.5, 0.40)
	w.Players[ID(5)].Profile.Ranks.Premier = nil
	w.Players[ID(3)].Profile.Bans = []leetify.Ban{{Platform: "faceit", PlatformNickname: "delta-faceit", BannedSince: "2024-03-02T10:00:00Z"}}
	w.Players[ID(6)].Profile = &leetify.Profile{PrivacyMode: "private", Steam64ID: ID(6)}
	w.Players[ID(7)].Status = 404
	w.Players[ID(8)].Status = 404

	for i := range 6 {
		g := Game{ID: fmt.Sprintf("duo-%d", i), Map: "de_mirage", Source: "matchmaking", Ago: time.Duration(i+1) * time.Hour,
			Mine: 13, Them: 7, Team: []int{1, 2}, Kills: map[int]int{1: 25, 2: 18}, Banned: i == 2 || i == 5}
		if i == 5 {
			g.Mine, g.Them = 9, 13
		}
		if i == 0 {
			g.Enemy = []int{4}
			g.Kills[4] = 10
			g.Aces = map[int]int{1: 1}
		}
		w.add(now, g)
	}
	for i := range 12 {
		w.add(now, Game{ID: fmt.Sprintf("solo3-%d", i), Map: "de_inferno", Source: "matchmaking_competitive",
			Ago: time.Duration(10+i) * time.Hour, Mine: 5, Them: 13, Team: []int{3}, Kills: map[int]int{3: 9}, Banned: i%4 == 0})
	}
	for i := range 3 {
		w.add(now, Game{ID: fmt.Sprintf("solo4-%d", i), Map: "de_nuke", Source: "matchmaking",
			Ago: time.Duration(30+i) * time.Hour, Mine: 13, Them: 11, Team: []int{4}, Kills: map[int]int{4: 20}})
	}
	w.add(now, Game{ID: "eco-1", Map: "de_dust2", Source: "matchmaking", Ago: 50 * time.Hour,
		Mine: 12, Them: 12, Team: []int{5}, Kills: map[int]int{5: 14}})
	return w
}

// Snapshot monta o que o Refresher montaria, sem passar por HTTP.
func (w *World) Snapshot(now time.Time) *store.Snapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := &store.Snapshot{UpdatedAt: now, Entries: map[string]*store.Entry{}, Steam: map[string]steam.Player{}, SteamAt: now,
		SteamStats: map[string]steam.CS2{}, SteamStatsAt: now}
	for _, id := range w.Order {
		pl := w.Players[id]
		s.Friends = append(s.Friends, pl.Friend)
		s.Steam[id] = steam.Player{SteamID: id, PersonaName: "persona-" + id[len(id)-2:],
			AvatarMedium: "https://avatars.steamstatic.com/" + id + "_medium.jpg",
			AvatarFull:   "https://avatars.steamstatic.com/" + id + "_full.jpg"}
		s.SteamStats[id] = SteamStats(id)
		switch {
		case pl.Status == 404:
			s.Entries[id] = &store.Entry{Status: leetify.StatusNotFound, FetchedAt: now}
		case pl.Profile.PrivacyMode != "public":
			s.Entries[id] = &store.Entry{Status: leetify.StatusPrivate, FetchedAt: now}
		default:
			out := map[string]string{}
			for _, m := range pl.Profile.RecentMatches {
				out[m.ID] = m.Outcome
			}
			s.Entries[id] = &store.Entry{Status: leetify.StatusOK, Profile: pl.Profile,
				Matches: store.Trim(pl.Matches, id, out), FetchedAt: now, MatchesAt: now}
		}
	}
	return s
}

// AddGame registra uma partida nova para os jogadores, como se o Leetify tivesse processado agora.
func (w *World) AddGame(now time.Time, g Game) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.add(now, g)
}

func (w *World) add(now time.Time, g Game) {
	at := now.Add(-g.Ago).UTC().Format(time.RFC3339)
	row := func(n, team int) leetify.MatchPlayerStats {
		k := g.Kills[n]
		rest := max(0, k-5*g.Aces[n]) // kills fora dos aces: metade em rounds de 2 kills, o resto em rounds de 1
		j := float64(k % 7)
		return leetify.MatchPlayerStats{Steam64ID: ID(n), Name: w.Players[ID(n)].Friend.Nome, InitialTeamNumber: float64(team),
			TotalKills: float64(k), TotalDeaths: 15, TotalAssists: 4, TotalDamage: float64(k * 90), DPR: p(float64(k*90) / 20),
			TotalHSKills: float64(k / 2), RoundsCount: float64(g.Mine + g.Them), Multi5k: float64(g.Aces[n]),
			Multi1k: float64(rest - 2*(rest/4)), Multi2k: float64(rest / 4),
			LeetifyRating: p(float64(k-15) / 100), FlashbangThrown: 4, FlashbangHitFoe: 2, FlashbangHitFriend: 1,
			CTLeetifyRating: p(float64(k-14) / 100), TLeetifyRating: p(float64(k-16) / 100), RoundsWon: float64(g.Mine), RoundsLost: float64(g.Them),
			Preaim: p(9 + 0.6*j), ReactionTime: p(0.55 - 0.01*j), Accuracy: p(0.3 + 0.01*j), AccuracyEnemySpotted: p(0.4 + 0.01*j),
			AccuracyHead: p(0.2 + 0.01*j), SprayAccuracy: p(0.35 + 0.01*j), CounterStrafingShotsGoodRatio: p(0.8 - 0.01*j),
			UtilityOnDeathAvg: p(120 + 5*j), HEFoesDamageAvg: p(6), HEFriendsDamageAvg: p(0.5), HEThrown: 2, MolotovThrown: 1, SmokeThrown: 2,
			FlashbangLeadingToKill: 1, FlashbangHitFoeAvgDuration: p(2.8), FlashAssist: 1, RoundsSurvivedPercentage: p(0.3),
			TradeKillOpportunities: 6, TradeKillsSucceed: 3, TradedDeathOpportunities: 7, TradedDeathsSucceed: 3}
	}
	put := func(n, team, mine, them int) {
		pl := w.Players[ID(n)]
		outcome := "tie"
		if mine > them {
			outcome = "win"
		} else if mine < them {
			outcome = "loss"
		}
		r := row(n, team)
		pl.Profile.RecentMatches = append([]leetify.RecentMatch{{ID: g.ID, FinishedAt: at, DataSource: g.Source, Outcome: outcome,
			MapName: g.Map, LeetifyRating: r.LeetifyRating, Score: []float64{float64(mine), float64(them)}}}, pl.Profile.RecentMatches...)
		pl.Matches = append([]leetify.Match{{ID: g.ID, FinishedAt: at, DataSource: g.Source, MapName: g.Map, HasBannedPlayer: g.Banned,
			TeamScores: []leetify.TeamScore{{TeamNumber: float64(team), Score: float64(mine)}, {TeamNumber: float64(5 - team), Score: float64(them)}},
			Stats:      []leetify.MatchPlayerStats{r}}}, pl.Matches...)
	}
	for _, n := range g.Team {
		put(n, 2, g.Mine, g.Them)
	}
	for _, n := range g.Enemy {
		put(n, 3, g.Them, g.Mine)
	}
}

func (w *World) Leetify() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.Calls.Add(1)
		if r.Header.Get("_leetify_key") != Key {
			w.BadKey.Add(1)
			http.Error(rw, `{"error":"bad key"}`, http.StatusUnauthorized)
			return
		}
		id := r.URL.Query().Get("steam64_id")
		w.mu.Lock()
		pl := w.Players[id]
		fail := w.FailOnce[id]
		delete(w.FailOnce, id)
		var body any
		status := http.StatusOK
		switch {
		case strings.HasPrefix(r.URL.Path, "/v2/matches/"):
			mid := strings.TrimPrefix(r.URL.Path, "/v2/matches/")
			var found *leetify.Match
			for _, other := range w.Players {
				for _, m := range other.Matches {
					if m.ID != mid {
						continue
					}
					if found == nil {
						cp := m
						cp.Stats = append([]leetify.MatchPlayerStats(nil), m.Stats...)
						found = &cp
						continue
					}
					found.Stats = append(found.Stats, m.Stats...)
				}
			}
			if found == nil {
				status = http.StatusNotFound
			} else {
				body = found
			}
		case fail:
			status = http.StatusTooManyRequests
			rw.Header().Set("Retry-After", "0")
		case pl == nil:
			status = http.StatusNotFound
		case pl.Status != 0:
			status = pl.Status
		case r.URL.Path == "/v3/profile":
			body = pl.Profile
		case r.URL.Path == "/v3/profile/matches":
			body = pl.Matches
		default:
			status = http.StatusNotFound
		}
		raw, _ := json.Marshal(body)
		w.mu.Unlock()
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(status)
		if status == http.StatusOK {
			rw.Write(raw)
		} else {
			rw.Write([]byte(`{"error":"x"}`))
		}
	}))
}

func Steam() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if strings.HasPrefix(r.URL.Path, "/inventory/") {
			json.NewEncoder(rw).Encode(map[string]any{"total_inventory_count": 5, "assets": []map[string]string{
				{"classid": "1", "instanceid": "0", "amount": "1"}, {"classid": "2", "instanceid": "0", "amount": "1"},
				{"classid": "2", "instanceid": "0", "amount": "1"}, {"classid": "3", "instanceid": "0", "amount": "1"}, {"classid": "4", "instanceid": "0", "amount": "1"},
			}, "descriptions": []map[string]any{
				{"classid": "4", "instanceid": "0", "marketable": 1, "market_hash_name": "AK-47 | Redline (Field-Tested)", "icon_url": "", "tags": []map[string]string{{"category": "Type", "localized_tag_name": "Rifle"}}},
				{"classid": "1", "instanceid": "0", "marketable": 1, "market_hash_name": "★ Karambit | Doppler (Factory New)", "icon_url": "-9a81dlWLwJ2UUGcVs_nsVtzdOEdtWwKGZZLQHTxDZ7I56KU0Zwwo4NUX4oFJZEHLbXH5ApeO4YmlhxYQknCRvCo04DEVlxkKgpovbSsLQJf2PLacDBA5ciJlY20k_jkI7fUhFRB4MRij7j-bPHilcv9yqZpX6M", "tags": []map[string]string{{"category": "Type", "localized_tag_name": "Knife"}}},
				{"classid": "2", "instanceid": "0", "market_hash_name": "Premier Season Two Medal", "icon_url": "-9a81dlWLwJ2UUGcVs_nsVtzdOEdtWwKGZZLQHTxDZ7I56KU0Zwwo4NUX4oFJZEHLbXH5ApeO4YmlhxYQknCRvCo04DEVlxkKgpovbSsLQJf2PLacDBA5ciJlY20k_jkI7fUhFRB4MRij7j", "tags": []map[string]string{{"category": "Type", "localized_tag_name": "Collectible"}}},
				{"classid": "3", "instanceid": "0", "market_hash_name": "10 Year Veteran Coin", "icon_url": "-9a81dlWLwJ2UUGcVs_nsVtzdOEdtWwKGZZLQHTxDZ7I56KU0Zwwo4NUX4oFJZEHLbXH5ApeO4YmlhxYQknCRvCo04DEVlxkKgpovbSsLQJf2PLacDBA5ciJlY20k_jkI7fUhFRB4MRij7j", "tags": []map[string]string{{"category": "Type", "localized_tag_name": "Collectible"}}},
			}})
			return
		}
		if q.Get("key") != SteamKey {
			http.Error(rw, "forbidden", http.StatusForbidden)
			return
		}
		reply := func(v any) { json.NewEncoder(rw).Encode(v) }
		id := q.Get("steamid")
		switch {
		case strings.HasSuffix(r.URL.Path, "/GetOwnedGames/v1/"):
			c := SteamStats(id)
			reply(map[string]any{"response": map[string]any{"games": []map[string]int{{"appid": 730, "playtime_forever": c.Minutes, "playtime_2weeks": c.Minutes2W}}}})
			return
		case strings.HasSuffix(r.URL.Path, "/GetUserStatsForGame/v2/"):
			c := SteamStats(id)
			reply(map[string]any{"playerstats": map[string]any{"stats": []map[string]any{
				{"name": "total_kills", "value": c.Kills}, {"name": "total_deaths", "value": c.Deaths},
				{"name": "total_kills_headshot", "value": c.HSKills}, {"name": "total_mvps", "value": c.MVPs},
				{"name": "total_matches_played", "value": c.Matches}, {"name": "total_matches_won", "value": c.MatchesWon},
			}}})
			return
		case strings.HasSuffix(r.URL.Path, "/GetRecentlyPlayedGames/v1/"):
			reply(map[string]any{"response": map[string]any{"games": []map[string]any{
				{"appid": 730, "name": "Counter-Strike 2", "playtime_2weeks": SteamStats(id).Minutes2W},
				{"appid": 438100, "name": "VRChat", "playtime_2weeks": 1200},
			}}})
			return
		case strings.HasSuffix(r.URL.Path, "/GetSteamLevel/v1/"):
			reply(map[string]any{"response": map[string]int{"player_level": SteamStats(id).Level}})
			return
		case strings.HasSuffix(r.URL.Path, "/ResolveVanityURL/v1/"):
			// "lobo07" vira ID(7); o resto não existe.
			name := q.Get("vanityurl")
			if n, err := strconv.Atoi(strings.TrimPrefix(name, "lobo")); err == nil && strings.HasPrefix(name, "lobo") {
				reply(map[string]any{"response": map[string]any{"steamid": ID(n), "success": 1}})
				return
			}
			reply(map[string]any{"response": map[string]any{"success": 42, "message": "No match"}})
			return
		case strings.HasSuffix(r.URL.Path, "/GetPlayerBans/v1/"):
			var ps []map[string]any
			for _, id := range strings.Split(q.Get("steamids"), ",") {
				ps = append(ps, map[string]any{"SteamId": id, "NumberOfVACBans": 0, "NumberOfGameBans": 0})
			}
			reply(map[string]any{"players": ps})
			return
		}
		var players []map[string]string
		for _, id := range strings.Split(q.Get("steamids"), ",") {
			players = append(players, map[string]string{
				"steamid": id, "personaname": "persona-" + id[len(id)-2:],
				"avatarmedium": "https://avatars.steamstatic.com/" + id + "_medium.jpg",
				"avatarfull":   "https://avatars.steamstatic.com/" + id + "_full.jpg",
				"profileurl":   "https://steamcommunity.com/profiles/" + id,
			})
		}
		reply(map[string]any{"response": map[string]any{"players": players}})
	}))
}

// SteamStats inventa números da Steam para um steam64, sempre os mesmos.
func SteamStats(id string) steam.CS2 {
	n := 0
	for _, r := range id {
		n = n*31 + int(r)
	}
	if n < 0 {
		n = -n
	}
	kills := 20000 + n%40000
	return steam.CS2{
		Minutes: (800 + n%3000) * 60, Minutes2W: (n % 25) * 60, HasTime: true,
		Kills: kills, Deaths: kills - 3000 + n%6000, HSKills: kills * (35 + n%25) / 100, MVPs: 2000 + n%3000,
		Matches: 1500 + n%2000, MatchesWon: 700 + n%1000, HasStats: true, Level: 10 + n%80,
	}
}
