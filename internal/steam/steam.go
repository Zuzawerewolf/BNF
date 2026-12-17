package steam

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Player struct {
	SteamID      string `json:"steamid"`
	PersonaName  string `json:"personaname"`
	AvatarMedium string `json:"avatarmedium"`
	AvatarFull   string `json:"avatarfull"`
	ProfileURL   string `json:"profileurl"`
	// GameID é o jogo aberto agora ("730" é o CS2). Só aparece com o perfil público.
	GameID string `json:"gameid,omitempty"`
	// PersonaState: 0 offline, 1 online, 2 ocupado, 3 ausente...
	PersonaState int   `json:"personastate"`
	TimeCreated  int64 `json:"timecreated,omitempty"`
	// LobbySteamID aparece quando a pessoa está num lobby aberto para amigos.
	LobbySteamID string `json:"lobbysteamid,omitempty"`
}

// PlayingCS diz se a pessoa está com o CS2 aberto agora.
func (p Player) PlayingCS() bool { return p.GameID == "730" }

type Client struct {
	Key     string
	BaseURL string
	// CommunityURL é a comunidade da Steam, de onde vem o inventário.
	CommunityURL string
	HTTP         *http.Client
}

func NewClient(key string) *Client {
	return &Client{Key: key, BaseURL: "https://api.steampowered.com", HTTP: &http.Client{Timeout: 15 * time.Second}}
}

var avatarHost = regexp.MustCompile(`^https://avatars\.(fastly\.|akamai\.|cloudflare\.)?steamstatic\.com/`)

// SafeAvatar só deixa passar avatar servido pela CDN da Steam, que é a origem liberada no CSP.
func SafeAvatar(u string) string {
	if avatarHost.MatchString(u) {
		return u
	}
	return ""
}

// Summaries busca nome e avatar em lotes de 100, que é o máximo do GetPlayerSummaries.
func (c *Client) Summaries(ctx context.Context, ids []string) (map[string]Player, error) {
	out := make(map[string]Player, len(ids))
	if c.Key == "" {
		return out, fmt.Errorf("steam: STEAM_API_KEY vazia")
	}
	for i := 0; i < len(ids); i += 100 {
		end := min(i+100, len(ids))
		q := url.Values{"key": {c.Key}, "steamids": {strings.Join(ids[i:end], ",")}}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/ISteamUser/GetPlayerSummaries/v2/?"+q.Encode(), nil)
		if err != nil {
			return out, err
		}
		res, err := c.HTTP.Do(req)
		if err != nil {
			return out, fmt.Errorf("steam: GetPlayerSummaries: %w", redact(err, c.Key))
		}
		var body struct {
			Response struct {
				Players []Player `json:"players"`
			} `json:"response"`
		}
		err = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return out, fmt.Errorf("steam: GetPlayerSummaries HTTP %d", res.StatusCode)
		}
		if err != nil {
			return out, fmt.Errorf("steam: JSON inválido: %w", err)
		}
		for _, p := range body.Response.Players {
			p.AvatarMedium = SafeAvatar(p.AvatarMedium)
			p.AvatarFull = SafeAvatar(p.AvatarFull)
			out[p.SteamID] = p
		}
	}
	return out, nil
}

// O erro do net/http traz a URL inteira, e a URL leva a chave.
func redact(err error, key string) error {
	if key == "" {
		return err
	}
	return fmt.Errorf("%s", strings.ReplaceAll(err.Error(), key, "***"))
}

// ErrNoVanity é quando a Steam não acha o apelido do link steamcommunity.com/id/...
var ErrNoVanity = fmt.Errorf("steam: apelido não encontrado")

// ResolveVanity troca o apelido do link steamcommunity.com/id/<apelido> pelo steam64.
func (c *Client) ResolveVanity(ctx context.Context, vanity string) (string, error) {
	if c.Key == "" {
		return "", fmt.Errorf("steam: STEAM_API_KEY vazia")
	}
	q := url.Values{"key": {c.Key}, "vanityurl": {vanity}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/ISteamUser/ResolveVanityURL/v1/?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("steam: ResolveVanityURL: %w", redact(err, c.Key))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("steam: ResolveVanityURL HTTP %d", res.StatusCode)
	}
	var body struct {
		Response struct {
			SteamID string `json:"steamid"`
			Success int    `json:"success"`
		} `json:"response"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&body); err != nil {
		return "", fmt.Errorf("steam: JSON inválido: %w", err)
	}
	if body.Response.Success != 1 || body.Response.SteamID == "" {
		return "", ErrNoVanity
	}
	return body.Response.SteamID, nil
}

var (
	// ErrMatchAuth é a Steam recusando o código de autenticação do histórico de partidas.
	ErrMatchAuth = fmt.Errorf("steam: código de autenticação recusado")
	// ErrMatchKnown é a Steam recusando o código da partida (de outra pessoa ou velho demais).
	ErrMatchKnown = fmt.Errorf("steam: código da partida recusado")
)

// CheckMatchCodes confere com a Steam os códigos que alguém passou no /demos, pela mesma
// chamada que o gravador usa (ICSGOPlayers_730/GetNextMatchSharingCode): 200 e 202 valem,
// 403 é o código de autenticação errado e 412 é o código da partida que não bate.
func (c *Client) CheckMatchCodes(ctx context.Context, steam64, auth, known string) error {
	if c.Key == "" {
		return fmt.Errorf("steam: STEAM_API_KEY vazia")
	}
	q := url.Values{"key": {c.Key}, "steamid": {steam64}, "steamidkey": {auth}, "knowncode": {known}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/ICSGOPlayers_730/GetNextMatchSharingCode/v1/?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("steam: GetNextMatchSharingCode: %w", redact(redact(err, c.Key), auth))
	}
	io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK, http.StatusAccepted:
		return nil
	case http.StatusForbidden:
		return ErrMatchAuth
	case http.StatusPreconditionFailed:
		return ErrMatchKnown
	default:
		return fmt.Errorf("steam: GetNextMatchSharingCode HTTP %d", res.StatusCode)
	}
}
