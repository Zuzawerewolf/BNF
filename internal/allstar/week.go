package allstar

import (
	"context"
	"net/http"
	"slices"
	"time"
)

const WeekSpan = 7 * 24 * time.Hour

const weekPages = 4

// A nota pública do Allstar soma um bônus de GOTV e quase ignora o clutch.
// playScore fica só com o que descreve a jogada.
func playScore(parts []struct {
	Key   string  `json:"key"`
	Score float64 `json:"score"`
}) float64 {
	var n float64
	for _, p := range parts {
		switch p.Key {
		case "kill count", "situational", "headshots":
			n += p.Score
		}
	}
	return n
}

// Window é os últimos sete dias. Se o clip mais novo é mais velho que isso,
// a janela recua até a última semana em que alguém da lista teve clip.
func Window(newest, now time.Time) (from, to time.Time) {
	to = now.UTC()
	if !newest.IsZero() && to.Sub(newest) > WeekSpan {
		to = newest.UTC()
	}
	return to.Add(-WeekSpan), to
}

// PickWeek escolhe a maior nota de jogada dentro da janela.
// Empate fica com quem fez primeiro. View não entra.
func PickWeek(clips []Clip, from, to time.Time) *Clip {
	var best *Clip
	for i := range clips {
		c := &clips[i]
		if c.ID == "" || c.URL == "" || c.Play <= 0 || c.CreatedAt.IsZero() {
			continue
		}
		if c.CreatedAt.Before(from) || c.CreatedAt.After(to) {
			continue
		}
		if best == nil || c.Play > best.Play || (c.Play == best.Play && c.CreatedAt.Before(best.CreatedAt)) ||
			(c.Play == best.Play && c.CreatedAt.Equal(best.CreatedAt) && c.ID < best.ID) {
			best = c
		}
	}
	if best == nil {
		return nil
	}
	out := *best
	return &out
}

const weekQuery = `query ($ids: [String!]!, $after: String, $since: ISO8601DateTime, $sort: ClipSort!) {
  clipsNew(first: 24, after: $after, sort: $sort, orientation: LANDSCAPE, filters: { game: CS2, playerGameIdentifiers: $ids, createdAfter: $since }) {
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
      scoreBreakdown { key score }
    }
    pageInfo { hasNextPage endCursor }
  }
}`

// Week devolve o clip da semana de quem está em steamIDs. Sem clip, devolve nil.
func (c *Client) Week(ctx context.Context, steamIDs []string, now time.Time) (*Week, error) {
	if c.Endpoint == "" {
		c.Endpoint = DefaultEndpoint
	}
	if c.HTTP == nil {
		c.HTTP = http.DefaultClient
	}
	latest, err := c.pageQuery(ctx, weekQuery, map[string]any{
		"ids": steamIDs, "after": nil, "since": nil, "sort": "LATEST",
	})
	if err != nil {
		return nil, err
	}
	var newest time.Time
	for _, n := range latest.nodes {
		if n.CreatedAt.After(newest) {
			newest = n.CreatedAt
		}
	}
	if newest.IsZero() {
		return nil, nil
	}
	recent := newestClips(latest.nodes, 5)
	from, to := Window(newest, now)
	var raw []Clip
	var after string
	for i := 0; i < weekPages; i++ {
		p, err := c.pageQuery(ctx, weekQuery, map[string]any{
			"ids": steamIDs, "after": nilIfEmpty(after), "since": from.UTC().Format(time.RFC3339), "sort": "BEST",
		})
		if err != nil {
			return nil, err
		}
		raw = append(raw, p.nodes...)
		if !p.more || p.next == "" || p.next == after {
			break
		}
		after = p.next
	}
	clip := PickWeek(raw, from, to)
	if clip == nil {
		return nil, nil
	}
	return &Week{Clip: *clip, Latest: recent, From: from, To: to}, nil
}

// newestClips devolve os mais novos, sem repetir id.
func newestClips(in []Clip, n int) []Clip {
	out := make([]Clip, 0, min(n, len(in)))
	seen := map[string]bool{}
	sorted := slices.Clone(in)
	slices.SortFunc(sorted, func(a, b Clip) int {
		if a.CreatedAt.Equal(b.CreatedAt) {
			if a.ID < b.ID {
				return -1
			}
			if a.ID > b.ID {
				return 1
			}
			return 0
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return 1
	})
	for _, c := range sorted {
		if c.ID == "" || c.URL == "" || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		out = append(out, c)
		if len(out) >= n {
			break
		}
	}
	return out
}
