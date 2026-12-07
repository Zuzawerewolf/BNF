package friends

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Friend segue o formato de data/friends.json do projeto original.
type Friend struct {
	Nome       string `json:"nome"`
	Steam64ID  string `json:"steam64_id"`
	LeetifyURL string `json:"leetify_url,omitempty"`
	SteamURL   string `json:"steam_url,omitempty"`
	// Partidas é quantas vezes essa pessoa jogou com o Zuza recentemente.
	// Só entra em quem o refresh descobre; a lista do repositório deixa em zero.
	Partidas int `json:"partidas,omitempty"`
}

var (
	steam64 = regexp.MustCompile(`^7656119\d{10}$`)
	fromURL = regexp.MustCompile(`(?:leetify\.com/app/profile|steamcommunity\.com/profiles)/(7656119\d{10})`)
)

// Parse valida a lista e falha com o nome dos dois amigos quando um ID se repete.
// Link de apelido (steamcommunity.com/id/...) não é resolvido aqui: precisa do steam64_id.
func Parse(raw []byte) ([]Friend, error) {
	var list []Friend
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("friends.json inválido: %w", err)
	}
	seen := map[string]string{}
	out := make([]Friend, 0, len(list))
	for i, f := range list {
		f.Nome = strings.TrimSpace(f.Nome)
		if f.Nome == "" {
			return nil, fmt.Errorf("friends.json: item %d sem nome", i+1)
		}
		if f.Steam64ID == "" {
			for _, u := range []string{f.LeetifyURL, f.SteamURL} {
				if m := fromURL.FindStringSubmatch(u); m != nil {
					f.Steam64ID = m[1]
					break
				}
			}
		}
		if !steam64.MatchString(f.Steam64ID) {
			return nil, fmt.Errorf("friends.json: %q sem steam64_id válido", f.Nome)
		}
		if other, dup := seen[f.Steam64ID]; dup {
			return nil, fmt.Errorf("friends.json: steam64_id %s duplicado (%q e %q)", f.Steam64ID, other, f.Nome)
		}
		seen[f.Steam64ID] = f.Nome
		out = append(out, f)
	}
	return out, nil
}
