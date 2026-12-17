// Package steamapi pergunta à Steam Web API qual foi a partida seguinte de alguém, a partir do
// código de autenticação do histórico de partidas e do último código de partida conhecido.
//
// ICSGOPlayers_730/GetNextMatchSharingCode responde:
//   - 200 com o código seguinte;
//   - 202 com "n/a" quando ainda não houve partida depois do conhecido;
//   - 403 quando o código de autenticação não vale (trocado ou apagado);
//   - 412 quando o código conhecido não é dessa pessoa ou é velho demais.
package steamapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrNoNew é quando ainda não houve partida depois do código conhecido.
	ErrNoNew = errors.New("nenhuma partida nova")
	// ErrAuth é a Steam recusando o código de autenticação.
	ErrAuth = errors.New("a Steam recusou o código de autenticação")
	// ErrKnown é a Steam recusando o código conhecido (de outra pessoa ou velho demais).
	ErrKnown = errors.New("a Steam recusou o código da última partida")
)

type Client struct {
	Key     string
	BaseURL string
	HTTP    *http.Client
}

func New(key string) *Client {
	return &Client{Key: key, BaseURL: "https://api.steampowered.com", HTTP: &http.Client{Timeout: 20 * time.Second}}
}

// Next devolve o código da partida seguinte à known.
func (c *Client) Next(ctx context.Context, steam64, auth, known string) (string, error) {
	if c.Key == "" {
		return "", errors.New("steam: STEAM_API_KEY vazia")
	}
	q := url.Values{"key": {c.Key}, "steamid": {steam64}, "steamidkey": {auth}, "knowncode": {known}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/ICSGOPlayers_730/GetNextMatchSharingCode/v1/?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		// O erro do net/http traz a URL, e a URL leva a chave e o código.
		msg := err.Error()
		for _, secret := range []string{c.Key, auth} {
			if len(secret) >= 4 {
				msg = strings.ReplaceAll(msg, secret, "***")
			}
		}
		return "", fmt.Errorf("steam: %s", msg)
	}
	defer res.Body.Close()
	var body struct {
		Result struct {
			NextCode string `json:"nextcode"`
		} `json:"result"`
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	switch res.StatusCode {
	case http.StatusOK, http.StatusAccepted:
	case http.StatusForbidden:
		return "", ErrAuth
	case http.StatusPreconditionFailed:
		return "", ErrKnown
	case http.StatusTooManyRequests:
		return "", errors.New("steam: limite de chamadas (429)")
	default:
		return "", fmt.Errorf("steam: HTTP %d", res.StatusCode)
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", fmt.Errorf("steam: resposta inválida: %w", err)
	}
	next := strings.TrimSpace(body.Result.NextCode)
	if next == "" || strings.EqualFold(next, "n/a") || next == known {
		return "", ErrNoNew
	}
	return next, nil
}
