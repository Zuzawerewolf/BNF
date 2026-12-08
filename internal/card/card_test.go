package card

import (
	"bytes"
	"image/png"
	"testing"
)

func TestRenderMonthly(t *testing.T) {
	out, err := RenderMonthly(Monthly{
		Title: "Fechamento de novembro", Subtitle: "Bad News Furs", Footer: "badnewsfurs.com.br",
		Top:   []Podium{{Name: "Shine", Value: "76.4"}, {Name: "Bel", Value: "73.3"}, {Name: "Um nome bem comprido demais para caber", Value: "72.6"}},
		Tiles: []Tile{{Label: "PARTIDAS", Value: "228", Sub: "101 vitórias"}, {Label: "VITÓRIAS", Value: "44%"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 1080 || b.Dy() != 1350 {
		t.Fatalf("tamanho: %v", b)
	}
}
