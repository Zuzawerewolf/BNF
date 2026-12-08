package leetify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const DefaultBaseURL = "https://api-public.cs-prod.leetify.com"

type Status string

const (
	StatusOK       Status = "ok"
	StatusNotFound Status = "not_found"
	StatusPrivate  Status = "private"
	StatusError    Status = "error"
)

var ErrNotFound = errors.New("leetify: perfil não encontrado")

type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
	// Pausa mínima entre duas chamadas; a API não publica o limite, então vamos devagar.
	MinGap   time.Duration
	Attempts int

	gate chan struct{}
	last chan time.Time
}

func NewClient(apiKey string) *Client {
	c := &Client{
		BaseURL:  DefaultBaseURL,
		APIKey:   apiKey,
		HTTP:     &http.Client{Timeout: 20 * time.Second},
		MinGap:   300 * time.Millisecond,
		Attempts: 4,
	}
	c.init()
	return c
}

func (c *Client) init() {
	c.gate = make(chan struct{}, 2)
	c.last = make(chan time.Time, 1)
	c.last <- time.Time{}
}

// HTTPError guarda o status para quem chama decidir entre manter o cache ou apagar.
type HTTPError struct {
	Code int
	Path string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("leetify: HTTP %d em %s", e.Code, e.Path) }

func (c *Client) get(ctx context.Context, path, steam64 string, out any) (time.Time, error) {
	return c.getPath(ctx, path+"?steam64_id="+url.QueryEscape(steam64), out)
}

func (c *Client) getPath(ctx context.Context, path string, out any) (time.Time, error) {
	if c.gate == nil {
		c.init()
	}
	u := c.BaseURL + path
	var lastErr error
	for attempt := 1; attempt <= c.Attempts; attempt++ {
		fetched, retryAfter, err := c.once(ctx, u, path, out)
		if err == nil {
			return fetched, nil
		}
		lastErr = err
		var he *HTTPError
		if errors.Is(err, ErrNotFound) || (errors.As(err, &he) && he.Code < 500 && he.Code != 429) {
			return time.Time{}, err
		}
		if attempt == c.Attempts {
			break
		}
		wait := time.Duration(1<<(attempt-1)) * time.Second
		if retryAfter > wait {
			wait = retryAfter
		}
		select {
		case <-ctx.Done():
			return time.Time{}, ctx.Err()
		case <-time.After(wait):
		}
	}
	return time.Time{}, lastErr
}

func (c *Client) once(ctx context.Context, u, path string, out any) (time.Time, time.Duration, error) {
	select {
	case c.gate <- struct{}{}:
	case <-ctx.Done():
		return time.Time{}, 0, ctx.Err()
	}
	defer func() { <-c.gate }()

	prev := <-c.last
	if d := c.MinGap - time.Since(prev); d > 0 {
		time.Sleep(d)
	}
	c.last <- time.Now()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return time.Time{}, 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "BNF/2 (+https://badnewsfurs.com.br)")
	if c.APIKey != "" {
		req.Header.Set("_leetify_key", c.APIKey)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return time.Time{}, 0, err
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode == http.StatusNotFound:
		io.Copy(io.Discard, res.Body)
		return time.Time{}, 0, ErrNotFound
	case res.StatusCode != http.StatusOK:
		io.Copy(io.Discard, res.Body)
		ra, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		return time.Time{}, time.Duration(ra) * time.Second, &HTTPError{Code: res.StatusCode, Path: path}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(out); err != nil {
		return time.Time{}, 0, fmt.Errorf("leetify: JSON inválido em %s: %w", path, err)
	}
	fetched := time.Now().UTC()
	if d, err := http.ParseTime(res.Header.Get("Date")); err == nil {
		fetched = d.UTC()
	}
	return fetched, 0, nil
}

func (c *Client) Profile(ctx context.Context, steam64 string) (*Profile, time.Time, error) {
	var p Profile
	t, err := c.get(ctx, "/v3/profile", steam64, &p)
	if err != nil {
		return nil, t, err
	}
	return &p, t, nil
}

func (c *Client) Matches(ctx context.Context, steam64 string) ([]Match, time.Time, error) {
	var m []Match
	t, err := c.get(ctx, "/v3/profile/matches", steam64, &m)
	return m, t, err
}

// Match lê a partida inteira. O /v3/profile/matches só devolve a linha de quem foi consultado;
// /v2/matches traz os dois times.
func (c *Client) Match(ctx context.Context, id string) (*Match, time.Time, error) {
	var m Match
	t, err := c.getPath(ctx, "/v2/matches/"+url.PathEscape(id), &m)
	if err != nil {
		return nil, t, err
	}
	return &m, t, nil
}
