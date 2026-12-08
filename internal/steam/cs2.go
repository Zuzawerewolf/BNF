package steam

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CS2 são os números do CS2 que a Steam entrega para perfil com detalhes de jogo públicos.
// As estatísticas de carreira vêm desde o CS:GO e a Steam não separa as duas.
type CS2 struct {
	// Minutes e Minutes2W são minutos de jogo, no total e nas últimas duas semanas.
	Minutes   int  `json:"minutes"`
	Minutes2W int  `json:"minutes_2w"`
	HasTime   bool `json:"has_time,omitempty"`

	Kills      int  `json:"kills,omitempty"`
	Deaths     int  `json:"deaths,omitempty"`
	HSKills    int  `json:"hs_kills,omitempty"`
	MVPs       int  `json:"mvps,omitempty"`
	Matches    int  `json:"matches,omitempty"`
	MatchesWon int  `json:"matches_won,omitempty"`
	HasStats   bool `json:"has_stats,omitempty"`
	// Fun são números de carreira para os fun facts: kills por arma, bombas, janelas...
	Fun map[string]int `json:"fun,omitempty"`

	Level   int `json:"level,omitempty"`
	VACBans int `json:"vac_bans,omitempty"`
	GameBan int `json:"game_bans,omitempty"`

	FetchedAt time.Time `json:"fetched_at"`
}

// Hours é o total de horas de CS2.
func (c CS2) Hours() int { return c.Minutes / 60 }

// Hours2W é quantas horas de CS2 nas últimas duas semanas.
func (c CS2) Hours2W() float64 { return float64(c.Minutes2W) / 60 }

// KD é kills por morte na carreira, ou 0 sem dados.
func (c CS2) KD() float64 {
	if !c.HasStats || c.Deaths == 0 {
		return 0
	}
	return float64(c.Kills) / float64(c.Deaths)
}

// HS é a porcentagem de kills com headshot na carreira.
func (c CS2) HS() float64 {
	if !c.HasStats || c.Kills == 0 {
		return 0
	}
	return 100 * float64(c.HSKills) / float64(c.Kills)
}

// WinRate é a porcentagem de partidas ganhas na carreira.
func (c CS2) WinRate() float64 {
	if !c.HasStats || c.Matches == 0 {
		return 0
	}
	return 100 * float64(c.MatchesWon) / float64(c.Matches)
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	q.Set("key", c.Key)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return redact(err, c.Key)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("steam %s: %w", path, redact(err, c.Key))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		// Perfil privado responde 403 ou 500 no GetUserStatsForGame.
		return fmt.Errorf("steam %s: HTTP %d", path, res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out); err != nil {
		return fmt.Errorf("steam %s: JSON inválido: %w", path, err)
	}
	return nil
}

// Stats busca horas, estatísticas de carreira e nível de uma pessoa.
// O que estiver fechado no perfil fica zerado, sem erro.
func (c *Client) Stats(ctx context.Context, id string, now time.Time) (CS2, error) {
	out := CS2{FetchedAt: now}
	if c.Key == "" {
		return out, fmt.Errorf("steam: STEAM_API_KEY vazia")
	}
	var owned struct {
		Response struct {
			Games []struct {
				AppID    int `json:"appid"`
				Forever  int `json:"playtime_forever"`
				TwoWeeks int `json:"playtime_2weeks"`
			} `json:"games"`
		} `json:"response"`
	}
	err := c.get(ctx, "/IPlayerService/GetOwnedGames/v1/", url.Values{
		"steamid": {id}, "appids_filter[0]": {"730"}, "include_played_free_games": {"1"},
	}, &owned)
	if err != nil {
		return out, err
	}
	for _, g := range owned.Response.Games {
		if g.AppID == 730 {
			out.Minutes, out.Minutes2W, out.HasTime = g.Forever, g.TwoWeeks, true
		}
	}

	var stats struct {
		PlayerStats struct {
			Stats []struct {
				Name  string `json:"name"`
				Value int    `json:"value"`
			} `json:"stats"`
		} `json:"playerstats"`
	}
	if err := c.get(ctx, "/ISteamUserStats/GetUserStatsForGame/v2/", url.Values{"steamid": {id}, "appid": {"730"}}, &stats); err == nil {
		for _, s := range stats.PlayerStats.Stats {
			if funStat(s.Name) {
				if out.Fun == nil {
					out.Fun = map[string]int{}
				}
				out.Fun[s.Name] = s.Value
			}
			switch s.Name {
			case "total_kills":
				out.Kills = s.Value
			case "total_deaths":
				out.Deaths = s.Value
			case "total_kills_headshot":
				out.HSKills = s.Value
			case "total_mvps":
				out.MVPs = s.Value
			case "total_matches_played":
				out.Matches = s.Value
			case "total_matches_won":
				out.MatchesWon = s.Value
			}
		}
		out.HasStats = out.Kills > 0 || out.Matches > 0
	}

	var level struct {
		Response struct {
			Level int `json:"player_level"`
		} `json:"response"`
	}
	if err := c.get(ctx, "/IPlayerService/GetSteamLevel/v1/", url.Values{"steamid": {id}}, &level); err == nil {
		out.Level = level.Response.Level
	}
	return out, nil
}

// funStat diz se o número entra nos fun facts.
func funStat(name string) bool {
	if strings.HasPrefix(name, "total_kills_") {
		return true
	}
	switch name {
	case "total_planted_bombs", "total_defused_bombs", "total_broken_windows", "total_weapons_donated",
		"total_dominations", "total_revenges", "total_money_earned", "total_shots_fired", "total_shots_hit",
		"total_wins_pistolround", "total_rescued_hostages":
		return true
	}
	return false
}

// Ban é o histórico de ban de uma conta.
type Ban struct {
	VAC  int `json:"vac,omitempty"`
	Game int `json:"game,omitempty"`
	// Days é há quantos dias saiu o último ban (0 sem ban).
	Days int `json:"days,omitempty"`
}

// Any diz se a conta tem algum ban de VAC ou de jogo.
func (b Ban) Any() bool { return b.VAC > 0 || b.Game > 0 }

// Bans devolve VAC e ban de jogo de várias pessoas, 100 por chamada.
func (c *Client) Bans(ctx context.Context, ids []string) (map[string]Ban, error) {
	out := map[string]Ban{}
	for i := 0; i < len(ids); i += 100 {
		end := min(i+100, len(ids))
		var body struct {
			Players []struct {
				SteamID string `json:"SteamId"`
				VAC     int    `json:"NumberOfVACBans"`
				Game    int    `json:"NumberOfGameBans"`
				Days    int    `json:"DaysSinceLastBan"`
			} `json:"players"`
		}
		if err := c.get(ctx, "/ISteamUser/GetPlayerBans/v1/", url.Values{"steamids": {strings.Join(ids[i:end], ",")}}, &body); err != nil {
			return out, err
		}
		for _, p := range body.Players {
			out[p.SteamID] = Ban{VAC: p.VAC, Game: p.Game, Days: p.Days}
		}
	}
	return out, nil
}
