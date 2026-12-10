package allstar

import (
	"bytes"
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

const DefaultEndpoint = "https://a1.allstar.gg/graphql"

const (
	pageSize  = 24
	maxPages  = 2
	PerPlayer = 24
	MaxClips  = 600
)

// Clip é um highlight público de CS2. A ordem vem do ranking BEST do Allstar.
type Clip struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	SteamID   string    `json:"steam64_id"`
	URL       string    `json:"url"`
	Thumb     string    `json:"thumb"`
	Views     int       `json:"views"`
	Duration  int       `json:"duration"`
	CreatedAt time.Time `json:"created_at"`
	// PlayedAt é a hora da partida no Allstar, quando a consulta traz moment.match.
	PlayedAt time.Time `json:"played_at,omitzero"`
	// Match é o id da partida da matilha, quando já ligamos o clipe a ela.
	Match string `json:"match,omitempty"`
	// Play é a nota da jogada: kills, clutch e headshot. Sem view e sem bônus de gravação.
	Play float64 `json:"play,omitempty"`
	// Tags marca o tipo da jogada (ace, teamkill, knife). O título também entra na hora de mostrar.
	Tags []string `json:"tags,omitempty"`
}

// Week é o clip vencedor de um intervalo de sete dias e os clips mais novos da lista.
type Week struct {
	Clip   Clip      `json:"clip"`
	Latest []Clip    `json:"latest,omitempty"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
}

type Client struct {
	Endpoint string
	HTTP     *http.Client
}

func NewClient() *Client {
	return &Client{
		Endpoint: DefaultEndpoint,
		HTTP:     &http.Client{Timeout: 25 * time.Second},
	}
}

const clipsQuery = `query ($ids: [String!]!, $after: String) {
  clipsNew(first: 24, after: $after, sort: BEST, orientation: LANDSCAPE, filters: { game: CS2, playerGameIdentifiers: $ids }) {
    nodes {
      id
      title
      views
      duration
      url(orientation: LANDSCAPE)
      thumbnailUrl(style: STANDARD)
      playerGameIdentifier
      createdAt
      moment { match { matchPlayedAt } }
    }
    pageInfo { hasNextPage endCursor }
  }
}`

type page struct {
	nodes []Clip
	next  string
	more  bool
}

// Best busca as páginas do ranking BEST e fica só com quem está em steamIDs.
func (c *Client) Best(ctx context.Context, steamIDs []string) ([]Clip, error) {
	if c.Endpoint == "" {
		c.Endpoint = DefaultEndpoint
	}
	if c.HTTP == nil {
		c.HTTP = http.DefaultClient
	}
	allow := map[string]struct{}{}
	for _, id := range steamIDs {
		if id != "" {
			allow[id] = struct{}{}
		}
	}
	var raw []Clip
	var after string
	for i := 0; i < maxPages; i++ {
		p, err := c.page(ctx, steamIDs, after)
		if err != nil {
			return nil, err
		}
		raw = append(raw, p.nodes...)
		if !p.more || p.next == "" || p.next == after {
			break
		}
		after = p.next
	}
	// O ranking da matilha inteira só cobre duas páginas; quem tem menos de
	// PerPlayer nelas ganha uma busca só dele. Falha aqui não apaga o resto.
	count := map[string]int{}
	for _, cl := range Select(raw, allow) {
		count[cl.SteamID]++
	}
	for _, id := range steamIDs {
		if _, ok := allow[id]; !ok || count[id] >= PerPlayer {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		p, err := c.page(ctx, []string{id}, "")
		if err != nil {
			continue
		}
		raw = append(raw, p.nodes...)
	}
	return Select(raw, allow), nil
}

func (c *Client) page(ctx context.Context, ids []string, after string) (page, error) {
	return c.pageQuery(ctx, clipsQuery, map[string]any{"ids": ids, "after": nilIfEmpty(after)})
}

func (c *Client) pageQuery(ctx context.Context, query string, vars map[string]any) (page, error) {
	body, err := json.Marshal(map[string]any{
		"query":     query,
		"variables": vars,
	})
	if err != nil {
		return page{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return page{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return page{}, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return page{}, err
	}
	if res.StatusCode != http.StatusOK {
		return page{}, fmt.Errorf("allstar: HTTP %d", res.StatusCode)
	}
	var parsed struct {
		Data struct {
			ClipsNew struct {
				Nodes []struct {
					ID        string  `json:"id"`
					Title     string  `json:"title"`
					Views     int     `json:"views"`
					Duration  float64 `json:"duration"`
					URL       string  `json:"url"`
					Thumb     string  `json:"thumbnailUrl"`
					SteamID   string  `json:"playerGameIdentifier"`
					CreatedAt string  `json:"createdAt"`
					Moment    struct {
						Match struct {
							PlayedAt string `json:"matchPlayedAt"`
						} `json:"match"`
					} `json:"moment"`
					Breakdown []struct {
						Key   string  `json:"key"`
						Score float64 `json:"score"`
					} `json:"scoreBreakdown"`
				} `json:"nodes"`
				PageInfo struct {
					HasNext   bool   `json:"hasNextPage"`
					EndCursor string `json:"endCursor"`
				} `json:"pageInfo"`
			} `json:"clipsNew"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return page{}, fmt.Errorf("allstar: resposta inválida: %w", err)
	}
	if len(parsed.Errors) > 0 {
		return page{}, fmt.Errorf("allstar: %s", parsed.Errors[0].Message)
	}
	out := page{more: parsed.Data.ClipsNew.PageInfo.HasNext, next: parsed.Data.ClipsNew.PageInfo.EndCursor}
	for _, n := range parsed.Data.ClipsNew.Nodes {
		if !mediaURL(n.URL) || !mediaURL(n.Thumb) || n.ID == "" || n.SteamID == "" {
			continue
		}
		title := CleanTitle(n.Title)
		if title == "" {
			title = "Clip"
		}
		out.nodes = append(out.nodes, Clip{
			ID: n.ID, Title: title, SteamID: n.SteamID, URL: n.URL, Thumb: n.Thumb,
			Views: n.Views, Duration: int(n.Duration + 0.5), CreatedAt: parseTime(n.CreatedAt),
			PlayedAt: parseTime(n.Moment.Match.PlayedAt),
			Play:     playScore(n.Breakdown), Tags: TagsFrom(title),
		})
	}
	return out, nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func parseTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// CleanTitle tira o "Allstar Autocapture:" que o Allstar põe nos títulos automáticos.
func CleanTitle(t string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t), "Allstar Autocapture:"))
}

func mediaURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "allstar.gg" || strings.HasSuffix(h, ".allstar.gg")
}

// Select mantém a ordem recebida, descarta quem não está na lista e limita por pessoa.
func Select(in []Clip, allow map[string]struct{}) []Clip {
	if len(allow) == 0 {
		return nil
	}
	seen := map[string]int{}
	got := map[string]bool{}
	out := make([]Clip, 0, min(MaxClips, len(in)))
	for _, c := range in {
		if _, ok := allow[c.SteamID]; !ok || c.ID == "" || c.URL == "" {
			continue
		}
		if got[c.ID] || seen[c.SteamID] >= PerPlayer {
			continue
		}
		got[c.ID] = true
		seen[c.SteamID]++
		out = append(out, c)
		if len(out) >= MaxClips {
			break
		}
	}
	return out
}

// lateGap é o máximo que a hora da jogada no Allstar fica depois do fim que o Leetify grava.
// Nos dados reais o maior foi 54 minutos; passou disso, houve outra partida depois, que o
// Leetify ainda não trouxe.
const lateGap = 70 * time.Minute

// Fits diz se o clipe pode ser da partida em gameMap (de_mirage...) que terminou em end com
// rounds rounds jogados. Não acha a partida: só descarta as que com certeza não são (título
// com outro mapa, jogada de prorrogação numa partida sem prorrogação, ou jogada muito depois
// do fim).
func Fits(c Clip, gameMap string, end time.Time, rounds int) bool {
	title := strings.ToLower(c.Title)
	if rounds > 0 && rounds <= 24 && strings.Contains(title, "overtime") {
		return false
	}
	if m := titleMap(title); m != "" && gameMap != "" && !strings.Contains(strings.ToLower(gameMap), m) {
		return false
	}
	if !c.PlayedAt.IsZero() && !end.IsZero() && c.PlayedAt.Sub(end) > lateGap {
		return false
	}
	return true
}

// mapWords são os mapas que o Allstar põe no título ("Mirage AK-47 1V4 Clutch"), como
// aparecem no nome do mapa da partida (de_dust2).
var mapWords = []string{"mirage", "inferno", "nuke", "ancient", "anubis", "dust2", "train", "overpass",
	"vertigo", "cache", "office", "italy", "agency", "cobblestone", "thera", "mills", "basalt", "edin", "golden", "palais", "whistle", "jura", "grail", "brewery", "dogtown"}

var mapWord = regexp.MustCompile(`\b(dust ?ii|dust ?2|` + strings.Join(mapWords, "|") + `)\b`)

// titleMap devolve o mapa citado no título (já em minúsculas), ou "".
func titleMap(title string) string {
	m := mapWord.FindString(title)
	if strings.HasPrefix(m, "dust") {
		return "dust2"
	}
	return m
}
