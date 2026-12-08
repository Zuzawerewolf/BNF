package card

import (
	"image/color"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/vector"
)

// Tipos de etiqueta nos passos do guia.
const (
	PillButton = iota // botão da Perfeitinha
	PillCode          // comando para digitar
	PillTag           // como aparece na mensagem
)

// Pill é uma etiqueta: um botão, um comando ou um pedaço de mensagem.
type Pill struct {
	Text string
	Kind int
}

// Step é um passo do guia: título, até duas linhas de texto e as etiquetas.
type Step struct {
	Title string
	Body  string
	Pills []Pill
}

// Guide é um card de passo a passo, como o de como marcar mix.
type Guide struct {
	Title    string
	Subtitle string
	Steps    []Step
	Footer   string
}

var (
	btnBg  = color.RGBA{0x2b, 0x3a, 0x52, 0xff}
	codeBg = color.RGBA{0x22, 0x2a, 0x3c, 0xff}
	tagBg  = color.RGBA{0x1f, 0x3a, 0x30, 0xff}
	green  = color.RGBA{0x7c, 0xd9, 0x9b, 0xff}
)

// wrap quebra s em linhas de até max pixels; o que passar de n linhas é cortado com "…".
func wrap(s string, f font.Face, max, n int) []string {
	var lines []string
	cur := ""
	for _, w := range strings.Fields(s) {
		try := strings.TrimSpace(cur + " " + w)
		if cur != "" && width(try, f) > max {
			lines = append(lines, cur)
			cur = w
			continue
		}
		cur = try
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) > n {
		lines = lines[:n]
		lines[n-1] = fit(lines[n-1]+" …", f, max)
	}
	return lines
}

// RenderGuide desenha o passo a passo em 1080×1350, até cinco passos.
func RenderGuide(g Guide) ([]byte, error) {
	if loadErr != nil {
		return nil, loadErr
	}
	const W, H = 1080, 1350
	c := newCanvas(W, H)
	c.fillPath(accent, func(r *vector.Rasterizer) { roundRect(r, 64, 64, 96, 10, 5) })
	c.text(fit(g.Title, face("title", 68), W-128), face("title", 68), ink, 64, 160)
	c.text(fit(g.Subtitle, face("body", 30), W-128), face("body", 30), ink2, 64, 208)

	const top, sh, gap, textX = 244, 186, 12, 170
	maxW := W - 48 - textX - 36
	for i, s := range g.Steps {
		if i >= 5 {
			break
		}
		y := float32(top + i*(sh+gap))
		c.panel(48, y, W-96, sh)
		c.fillPath(accent, func(r *vector.Rasterizer) { circle(r, 108, y+58, 30) })
		c.centered(itoaPos(i), face("title", 34), bg, 108, int(y)+70)
		c.text(fit(s.Title, face("bold", 34), maxW), face("bold", 34), ink, textX, int(y)+70)
		// Com etiquetas embaixo, o texto tem uma linha só.
		n := 2
		if len(s.Pills) > 0 {
			n = 1
		}
		lines := wrap(s.Body, face("body", 25), maxW, n)
		for j, l := range lines {
			c.text(l, face("body", 25), ink2, textX, int(y)+106+j*32)
		}
		px := float32(textX)
		pf := face("bold", 24)
		for _, p := range s.Pills {
			pw := float32(width(p.Text, pf) + 40)
			if px+pw > W-72 {
				break
			}
			bgc, fg := btnBg, ink
			switch p.Kind {
			case PillCode:
				bgc, fg = codeBg, accent
			case PillTag:
				bgc, fg = tagBg, green
			}
			py := y + 124
			c.fillPath(bgc, func(r *vector.Rasterizer) { roundRect(r, px, py, pw, 44, 12) })
			c.centered(p.Text, pf, fg, int(px+pw/2), int(py)+31)
			px += pw + 12
		}
	}
	if g.Footer != "" {
		c.centered(fit(g.Footer, face("bold", 28), W-128), face("bold", 28), accent, W/2, H-44)
	}
	return c.png()
}
