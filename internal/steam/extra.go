package steam

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Game é um jogo das últimas duas semanas.
type Game struct {
	AppID     int    `json:"appid"`
	Name      string `json:"name"`
	Minutes2W int    `json:"minutes_2w"`
}

// RecentGames lista o que a pessoa jogou nas últimas duas semanas, do mais jogado ao menos.
func (c *Client) RecentGames(ctx context.Context, id string) ([]Game, error) {
	var body struct {
		Response struct {
			Games []struct {
				AppID    int    `json:"appid"`
				Name     string `json:"name"`
				TwoWeeks int    `json:"playtime_2weeks"`
			} `json:"games"`
		} `json:"response"`
	}
	if err := c.get(ctx, "/IPlayerService/GetRecentlyPlayedGames/v1/", url.Values{"steamid": {id}, "count": {"8"}}, &body); err != nil {
		return nil, err
	}
	out := make([]Game, 0, len(body.Response.Games))
	for _, g := range body.Response.Games {
		out = append(out, Game{AppID: g.AppID, Name: g.Name, Minutes2W: g.TwoWeeks})
	}
	return out, nil
}

// Item é algo do inventário de CS2 que vale mostrar: faca, luva, medalha ou moeda.
type Item struct {
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
	Kind string `json:"kind"`
}

// Inventory resume o inventário público de CS2.
type Inventory struct {
	Count   int       `json:"count"`
	Knives  []Item    `json:"knives,omitempty"`
	Gloves  []Item    `json:"gloves,omitempty"`
	Medals  []Item    `json:"medals,omitempty"`
	Premier []int     `json:"premier,omitempty"`
	Service []int     `json:"service,omitempty"`
	Veteran int       `json:"veteran,omitempty"`
	Private bool      `json:"private,omitempty"`
	At      time.Time `json:"at"`
	// Skins são os itens que dá para vender no mercado, com quantos de cada.
	Skins []Owned `json:"skins,omitempty"`
	// V é a versão do formato; inventário de versão antiga é relido na hora.
	V int `json:"v,omitempty"`
}

// InventoryVersion é a versão atual do resumo do inventário.
const InventoryVersion = 2

// Owned é um item vendável do inventário e quantos a pessoa tem.
type Owned struct {
	Name  string `json:"name"`
	Icon  string `json:"icon,omitempty"`
	Count int    `json:"n"`
}

// Showcase diz se tem algo para mostrar na vitrine.
func (i Inventory) Showcase() bool { return len(i.Knives)+len(i.Gloves)+len(i.Medals) > 0 }

// IconHost é de onde vêm as imagens dos itens.
const IconHost = "https://community.fastly.steamstatic.com"

var (
	iconID    = regexp.MustCompile(`^[A-Za-z0-9_-]{20,600}$`)
	premierRe = regexp.MustCompile(`^Premier Season (One|Two|Three|Four|Five|Six|Seven|Eight|Nine|Ten) Medal$`)
	serviceRe = regexp.MustCompile(`^(20\d\d) Service Medal$`)
	veteranRe = regexp.MustCompile(`^(\d+) Year Veteran Coin$`)
	seasonNum = map[string]int{"One": 1, "Two": 2, "Three": 3, "Four": 4, "Five": 5, "Six": 6, "Seven": 7, "Eight": 8, "Nine": 9, "Ten": 10}
)

// IconURL monta a URL da imagem de um item, só com id que parece id.
func IconURL(icon string) string {
	if !iconID.MatchString(icon) {
		return ""
	}
	return IconHost + "/economy/image/" + icon + "/96fx96f"
}

// Inventory lê o inventário público de CS2 na comunidade da Steam (sem chave).
// Perfil com inventário fechado volta com Private.
func (c *Client) Inventory(ctx context.Context, id string, now time.Time) (Inventory, error) {
	out := Inventory{At: now, V: InventoryVersion}
	base := c.CommunityURL
	if base == "" {
		base = "https://steamcommunity.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/inventory/"+url.PathEscape(id)+"/730/2?l=english&count=2000", nil)
	if err != nil {
		return out, err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return out, fmt.Errorf("steam inventário: %w", err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden, http.StatusUnauthorized:
		out.Private = true
		return out, nil
	default:
		return out, fmt.Errorf("steam inventário: HTTP %d", res.StatusCode)
	}
	var body struct {
		Total  int `json:"total_inventory_count"`
		Assets []struct {
			ClassID    string `json:"classid"`
			InstanceID string `json:"instanceid"`
			Amount     string `json:"amount"`
		} `json:"assets"`
		Descriptions []struct {
			ClassID    string `json:"classid"`
			InstanceID string `json:"instanceid"`
			Marketable int    `json:"marketable"`
			Name       string `json:"market_hash_name"`
			Icon       string `json:"icon_url"`
			Tags       []struct {
				Category string `json:"category"`
				Name     string `json:"localized_tag_name"`
			} `json:"tags"`
		} `json:"descriptions"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&body); err != nil {
		return out, fmt.Errorf("steam inventário: JSON inválido: %w", err)
	}
	out.Count = body.Total
	counts := map[string]int{}
	for _, a := range body.Assets {
		n, _ := strconv.Atoi(a.Amount)
		counts[a.ClassID+"_"+a.InstanceID] += max(n, 1)
	}
	skins := map[string]*Owned{}
	for _, d := range body.Descriptions {
		if d.Marketable == 1 && d.Name != "" {
			o := skins[d.Name]
			if o == nil {
				o = &Owned{Name: d.Name, Icon: d.Icon}
				skins[d.Name] = o
			}
			o.Count += max(counts[d.ClassID+"_"+d.InstanceID], 1)
		}
	}
	for _, o := range skins {
		out.Skins = append(out.Skins, *o)
	}
	slices.SortFunc(out.Skins, func(a, b Owned) int { return strings.Compare(a.Name, b.Name) })
	for _, d := range body.Descriptions {
		typ := ""
		for _, t := range d.Tags {
			if t.Category == "Type" {
				typ = t.Name
			}
		}
		name := strings.TrimSpace(d.Name)
		it := Item{Name: name, Icon: d.Icon}
		switch {
		case typ == "Knife":
			it.Kind = "knife"
			out.Knives = append(out.Knives, it)
		case typ == "Gloves":
			it.Kind = "gloves"
			out.Gloves = append(out.Gloves, it)
		case typ == "Collectible":
			it.Kind = "medal"
			out.Medals = append(out.Medals, it)
			if m := premierRe.FindStringSubmatch(name); m != nil {
				out.Premier = append(out.Premier, seasonNum[m[1]])
			}
			if m := serviceRe.FindStringSubmatch(name); m != nil {
				y, _ := strconv.Atoi(m[1])
				out.Service = append(out.Service, y)
			}
			if m := veteranRe.FindStringSubmatch(name); m != nil {
				y, _ := strconv.Atoi(m[1])
				out.Veteran = max(out.Veteran, y)
			}
		}
	}
	return out, nil
}
