package allstar

import "context"

// Os filtros públicos do Allstar. Team kill, team flash e faca não entram no ranking BEST.
var memeFilters = []struct {
	key, value, tag string
}{
	{"situational", "team-kill", "teamkill"},
	{"fail", "team-kill", "teamkill"},
	{"fail", "team-flash", "flash"},
	{"weapons", "knife", "knife"},
}

const memeQuery = `query ($ids: [String!]!, $key: String!, $value: String!) {
  clipsNew(first: 12, sort: LATEST, orientation: LANDSCAPE, filters: { game: CS2, playerGameIdentifiers: $ids, filters: [{key: $key, values: [$value]}] }) {
    nodes {
      id
      title
      views
      duration
      url(orientation: LANDSCAPE)
      thumbnailUrl(style: STANDARD)
      playerGameIdentifier
      createdAt
    }
    pageInfo { hasNextPage endCursor }
  }
}`

// Meme busca jogadas que o ranking dos melhores deixa de fora.
// Um filtro que falha não apaga o que os outros trouxeram.
func (c *Client) Meme(ctx context.Context, steamIDs []string) ([]Clip, error) {
	if c.Endpoint == "" {
		c.Endpoint = DefaultEndpoint
	}
	allow := map[string]struct{}{}
	for _, id := range steamIDs {
		if id != "" {
			allow[id] = struct{}{}
		}
	}
	var out []Clip
	var failed int
	for _, spec := range memeFilters {
		p, err := c.pageQuery(ctx, memeQuery, map[string]any{
			"ids": steamIDs, "key": spec.key, "value": spec.value,
		})
		if err != nil {
			failed++
			continue
		}
		for _, clip := range p.nodes {
			if _, ok := allow[clip.SteamID]; !ok {
				continue
			}
			clip.Tags = AddTag(clip.Tags, spec.tag)
			out = append(out, clip)
		}
	}
	if failed == len(memeFilters) {
		return nil, errAllFilters
	}
	return out, nil
}

var errAllFilters = errString("allstar: filtros de meme falharam")

type errString string

func (e errString) Error() string { return string(e) }

// WithMemes coloca as jogadas extras depois dos melhores, no máximo duas por pessoa.
func WithMemes(best, extra []Clip) []Clip {
	out := append([]Clip{}, best...)
	got := map[string]bool{}
	n := map[string]int{}
	for _, c := range out {
		got[c.ID] = true
	}
	for _, c := range extra {
		if c.ID == "" || c.URL == "" || got[c.ID] || n[c.SteamID] >= 2 {
			continue
		}
		got[c.ID] = true
		n[c.SteamID]++
		out = append(out, c)
		if len(out) >= 48 {
			break
		}
	}
	return out
}
