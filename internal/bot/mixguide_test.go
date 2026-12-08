package bot

import (
	"os"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/card"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func TestMixGuides(t *testing.T) {
	for name, g := range map[string]card.Guide{"guia": mixGuide("badnewsfurs.com.br"), "novo": mixNewsGuide("badnewsfurs.com.br")} {
		png, err := card.RenderGuide(g)
		if err != nil {
			t.Fatal(name, err)
		}
		if dir := os.Getenv("CARD_OUT"); dir != "" {
			os.WriteFile(dir+"/"+name+".png", png, 0o644)
		}
	}
}

func TestSteamByName(t *testing.T) {
	v := &stats.View{Players: []*stats.Player{{ID: "1", Name: "Zuza"}, {ID: "2", Name: "Lelute"}, {ID: "3", Name: "Kiwa"}, {ID: "4", Name: "kiwa"}}}
	for _, c := range []struct {
		u    User
		want string
	}{
		{User{FirstName: "Zuza werewolf"}, "1"},
		{User{FirstName: "Lelute 🔜 Bed"}, "2"},
		{User{FirstName: "Fulano", Username: "lelute"}, "2"},
		{User{FirstName: "Kiwa"}, ""}, // dois batem: não liga
		{User{FirstName: "Ninguém"}, ""},
	} {
		if got := steamByName(&c.u, v); got != c.want {
			t.Errorf("%q: %q, queria %q", c.u.FirstName, got, c.want)
		}
	}
}
