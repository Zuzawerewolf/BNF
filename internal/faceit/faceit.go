// Package faceit lê a FACEIT Data API v4 (https://docs.faceit.com/docs/data-api/data)
// com uma chave de servidor. Pelos termos do portal (developers.faceit.com/terms),
// o que vem daqui não pode virar banco permanente nem ficar guardado além do que
// o cabeçalho de cache permite; por isso cada resposta traz o próprio vencimento.
package faceit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const DefaultBaseURL = "https://open.faceit.com/data/v4"

// ErrNotFound quer dizer que a conta da Steam não tem FACEIT de CS2.
var ErrNotFound = errors.New("faceit: jogador não encontrado")

type Client struct {
	Key     string
	BaseURL string
	HTTP    *http.Client
}

func NewClient(key string) *Client {
	return &Client{Key: key, BaseURL: DefaultBaseURL, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

// Player é o resumo de CS2 de alguém na FACEIT.
type Player struct {
	ID       string `json:"id"`
	Nickname string `json:"nickname"`
	Level    int    `json:"level"`
	Elo      int    `json:"elo"`
	URL      string `json:"url,omitempty"`

	Matches  int     `json:"matches,omitempty"`
	WinRate  float64 `json:"win_rate,omitempty"`
	KD       float64 `json:"kd,omitempty"`
	HS       float64 `json:"hs,omitempty"`
	Streak   int     `json:"streak,omitempty"`
	Recent   []bool  `json:"recent,omitempty"`
	HasStats bool    `json:"has_stats,omitempty"`

	FetchedAt time.Time `json:"fetched_at"`
	// Expires é até quando dá para guardar, pelo Cache-Control da resposta.
	Expires time.Time `json:"expires"`
}

// Fresh diz se ainda pode ser mostrado.
func (p Player) Fresh(now time.Time) bool { return now.Before(p.Expires) }

// maxAge lê o max-age do Cache-Control; sem cabeçalho, vale def.
func maxAge(h http.Header, def time.Duration) time.Duration {
	cc := strings.ToLower(h.Get("Cache-Control"))
	if strings.Contains(cc, "no-store") {
		return 0
	}
	for _, part := range strings.Split(cc, ",") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(part), "max-age="); ok {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				return time.Duration(n) * time.Second
			}
		}
	}
	return def
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) (time.Duration, error) {
	u := c.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Accept", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("faceit %s: %w", path, err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return 0, ErrNotFound
	case res.StatusCode != http.StatusOK:
		return 0, fmt.Errorf("faceit %s: HTTP %d", path, res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out); err != nil {
		return 0, fmt.Errorf("faceit %s: JSON inválido: %w", path, err)
	}
	return maxAge(res.Header, time.Hour), nil
}

// BySteam acha a conta FACEIT de CS2 pelo steam64 e lê as estatísticas de carreira.
func (c *Client) BySteam(ctx context.Context, steam64 string, now time.Time) (Player, error) {
	if c.Key == "" {
		return Player{}, errors.New("faceit: FACEIT_API_KEY vazia")
	}
	var body struct {
		PlayerID  string `json:"player_id"`
		Nickname  string `json:"nickname"`
		FaceitURL string `json:"faceit_url"`
		Games     map[string]struct {
			Level int `json:"skill_level"`
			Elo   int `json:"faceit_elo"`
		} `json:"games"`
	}
	age, err := c.get(ctx, "/players", url.Values{"game": {"cs2"}, "game_player_id": {steam64}}, &body)
	if err != nil {
		return Player{}, err
	}
	g, ok := body.Games["cs2"]
	if !ok || body.PlayerID == "" {
		return Player{}, ErrNotFound
	}
	p := Player{ID: body.PlayerID, Nickname: body.Nickname, Level: g.Level, Elo: g.Elo, FetchedAt: now,
		URL: strings.ReplaceAll(body.FaceitURL, "{lang}", "en")}
	var st struct {
		Lifetime map[string]any `json:"lifetime"`
	}
	sage, err := c.get(ctx, "/players/"+url.PathEscape(body.PlayerID)+"/stats/cs2", nil, &st)
	if err == nil {
		lt := st.Lifetime
		p.Matches = int(num(lt["Matches"]))
		p.WinRate = num(lt["Win Rate %"])
		p.KD = num(lt["Average K/D Ratio"])
		p.HS = num(lt["Average Headshots %"])
		p.Streak = int(num(lt["Current Win Streak"]))
		if rs, ok := lt["Recent Results"].([]any); ok {
			for _, r := range rs {
				p.Recent = append(p.Recent, num(r) == 1)
			}
		}
		p.HasStats = p.Matches > 0
		age = min(age, sage)
	}
	p.Expires = now.Add(age)
	return p, nil
}

// num aceita número ou texto com número, que é como a FACEIT manda as estatísticas.
func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	}
	return 0
}
