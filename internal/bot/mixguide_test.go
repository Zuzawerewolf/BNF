package bot

import (
	"os"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/card"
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
