// Package pros lê a lista de pros brasileiros usada no comparativo da aba Pro.
package pros

import "encoding/json"

// Pro é um jogador profissional com o Steam64 que veio da conta FACEIT dele.
type Pro struct {
	Nick  string `json:"nick"`
	Steam string `json:"steam64_id"`
	// Probable diz que a conta FACEIT não é verificada, mas apelido, país e Elo batem.
	Probable bool   `json:"provavel,omitempty"`
	Team     string `json:"-"`
	Rank     int    `json:"-"`
}

// Load lê data/pros.json e devolve os pros na ordem do ranking.
func Load(raw []byte) ([]Pro, error) {
	var doc struct {
		Times []struct {
			Time      string `json:"time"`
			Rank      int    `json:"rank"`
			Jogadores []Pro  `json:"jogadores"`
		} `json:"times"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	var out []Pro
	for _, t := range doc.Times {
		for _, p := range t.Jogadores {
			if p.Steam == "" {
				continue
			}
			p.Team, p.Rank = t.Time, t.Rank
			out = append(out, p)
		}
	}
	return out, nil
}
