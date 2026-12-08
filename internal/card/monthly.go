package card

import (
	"image"
	"image/color"

	"golang.org/x/image/vector"
)

// Podium é um dos três primeiros: nome, nota e foto (pode faltar).
type Podium struct {
	Name   string
	Value  string
	Avatar image.Image
}

// Tile é um bloco de número: rótulo, valor grande e uma linha de apoio.
type Tile struct {
	Label string
	Value string
	Sub   string
}

// Monthly é o fechamento do mês.
type Monthly struct {
	Title    string
	Subtitle string
	Top      []Podium
	Tiles    []Tile
	Footer   string
}

// RenderMonthly desenha o fechamento em 1080×1350, que é o retrato que o Telegram mostra inteiro.
func RenderMonthly(m Monthly) ([]byte, error) {
	if loadErr != nil {
		return nil, loadErr
	}
	const W, H = 1080, 1350
	c := newCanvas(W, H)

	// Faixa de cor no topo, como a barra de acento dos cards do site.
	c.fillPath(accent, func(r *vector.Rasterizer) { roundRect(r, 64, 64, 96, 10, 5) })
	c.text(fit(m.Title, face("title", 68), W-128), face("title", 68), ink, 64, 160)
	c.text(fit(m.Subtitle, face("body", 30), W-128), face("body", 30), ink2, 64, 208)

	// Pódio: segundo à esquerda, primeiro no meio e mais alto, terceiro à direita.
	c.panel(48, 250, W-96, 470)
	c.text("TOP 3 DA NOTA DO GRUPO", face("bold", 24), ink3, 84, 300)
	type slot struct {
		i      int
		cx, cy float32
		rad    float32
		ring   color.Color
	}
	slots := []slot{{1, 260, 470, 82, silver}, {0, W / 2, 440, 104, gold}, {2, W - 260, 490, 74, bronze}}
	for _, s := range slots {
		if s.i >= len(m.Top) {
			continue
		}
		p := m.Top[s.i]
		c.avatar(p.Avatar, p.Name, s.cx, s.cy, s.rad, s.ring)
		// Número da posição num círculo, no canto do avatar.
		bx, by := s.cx+s.rad*0.72, s.cy-s.rad*0.72
		c.fillPath(s.ring, func(r *vector.Rasterizer) { circle(r, bx, by, 26) })
		c.centered(itoaPos(s.i), face("title", 32), bg, int(bx), int(by+11))
		nameFace := face("bold", 34)
		c.centered(fit(p.Name, nameFace, 280), nameFace, ink, int(s.cx), int(s.cy+s.rad+58))
		c.centered(p.Value, face("title", 44), s.ring, int(s.cx), int(s.cy+s.rad+108))
	}

	// Blocos de número em duas colunas.
	const top, tw, th, gap = 748, (W - 96 - 24) / 2, 152, 24
	for i, t := range m.Tiles {
		if i >= 6 {
			break
		}
		x := float32(48 + (i%2)*(tw+gap))
		y := float32(top + (i/2)*(th+gap))
		c.panel(x, y, tw, th)
		c.text(t.Label, face("bold", 22), ink3, int(x)+32, int(y)+46)
		valFace := face("title", 46)
		c.text(fit(t.Value, valFace, tw-64), valFace, ink, int(x)+32, int(y)+100)
		if t.Sub != "" {
			c.text(fit(t.Sub, face("body", 24), tw-64), face("body", 24), ink2, int(x)+32, int(y)+132)
		}
	}

	c.centered(m.Footer, face("bold", 28), accent, W/2, H-44)
	return c.png()
}

func itoaPos(i int) string { return string(rune('1' + i)) }
