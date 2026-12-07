package friends_test

import (
	"strings"
	"testing"

	bnf "github.com/Zuzawerewolf/BNF"
	"github.com/Zuzawerewolf/BNF/internal/friends"
)

func TestRepoFriendsJSON(t *testing.T) {
	list, err := friends.Parse(bnf.FriendsJSON)
	if err != nil {
		t.Fatalf("data/friends.json do repositório não passa na validação: %v", err)
	}
	if len(list) == 0 {
		t.Fatal("lista de amigos vazia")
	}
}

func TestParse(t *testing.T) {
	list, err := friends.Parse([]byte(`[
		{"nome": " Alfa ", "steam64_id": "76561198000000001"},
		{"nome": "Bravo", "leetify_url": "https://leetify.com/app/profile/76561198000000002"},
		{"nome": "Charlie", "steam_url": "https://steamcommunity.com/profiles/76561198000000003/"}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if list[0].Nome != "Alfa" || list[1].Steam64ID != "76561198000000002" || list[2].Steam64ID != "76561198000000003" {
		t.Errorf("parse errado: %+v", list)
	}

	bad := map[string]string{
		"duplicado": `[{"nome":"A","steam64_id":"76561198000000001"},{"nome":"B","steam64_id":"76561198000000001"}]`,
		"sem nome":  `[{"nome":"  ","steam64_id":"76561198000000001"}]`,
		"id ruim":   `[{"nome":"A","steam64_id":"123"}]`,
		"apelido":   `[{"nome":"A","steam_url":"https://steamcommunity.com/id/apelido"}]`,
		"json":      `{`,
	}
	for name, raw := range bad {
		if _, err := friends.Parse([]byte(raw)); err == nil {
			t.Errorf("%s: devia falhar", name)
		}
	}
	_, err = friends.Parse([]byte(bad["duplicado"]))
	if !strings.Contains(err.Error(), `"A"`) || !strings.Contains(err.Error(), `"B"`) {
		t.Errorf("erro de duplicado tem que citar os dois nomes: %v", err)
	}
}
