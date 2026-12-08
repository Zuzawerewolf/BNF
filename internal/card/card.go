// Package card desenha as imagens que a Perfeitinha manda no Telegram, com as cores
// e o jeito dos cards do site. Tudo em PNG, sem navegador: fontes embutidas e
// formas desenhadas com anti-aliasing pelo golang.org/x/image/vector.
package card

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

//go:embed fonts/Quicksand-Bold.ttf
var titleTTF []byte

//go:embed fonts/NotoSans-Bold.ttf
var boldTTF []byte

//go:embed fonts/NotoSans-Regular.ttf
var bodyTTF []byte

// Cores do tema escuro do site.
var (
	bg      = color.RGBA{0x12, 0x17, 0x22, 0xff}
	surface = color.RGBA{0x1a, 0x22, 0x30, 0xff}
	line    = color.RGBA{0x31, 0x40, 0x58, 0xff}
	ink     = color.RGBA{0xe8, 0xee, 0xf8, 0xff}
	ink2    = color.RGBA{0xb6, 0xc2, 0xd6, 0xff}
	ink3    = color.RGBA{0x84, 0x93, 0xab, 0xff}
	accent  = color.RGBA{0x8e, 0xa2, 0xff, 0xff}
	gold    = color.RGBA{0xd9, 0xa2, 0x27, 0xff}
	silver  = color.RGBA{0x9a, 0xa6, 0xb1, 0xff}
	bronze  = color.RGBA{0xc2, 0x7b, 0x47, 0xff}
)

var (
	parsed  sync.Once
	fonts   = map[string]*opentype.Font{}
	faces   sync.Map
	loadErr error
)

func loadFonts() {
	for name, raw := range map[string][]byte{"title": titleTTF, "bold": boldTTF, "body": bodyTTF} {
		f, err := opentype.Parse(raw)
		if err != nil {
			loadErr = err
			return
		}
		fonts[name] = f
	}
}

// face devolve a fonte no tamanho pedido, guardada para reaproveitar.
func face(name string, size float64) font.Face {
	parsed.Do(loadFonts)
	key := name + ":" + strconv.FormatFloat(size, 'f', 1, 64)
	if f, ok := faces.Load(key); ok {
		return f.(font.Face)
	}
	f, err := opentype.NewFace(fonts[name], &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil
	}
	faces.Store(key, f)
	return f
}

// canvas é a imagem em desenho.
type canvas struct {
	img *image.RGBA
}

func newCanvas(w, h int) *canvas {
	c := &canvas{img: image.NewRGBA(image.Rect(0, 0, w, h))}
	draw.Draw(c.img, c.img.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	return c
}

// fillPath pinta a forma desenhada em r com a cor col, com anti-aliasing.
func (c *canvas) fillPath(col color.Color, path func(r *vector.Rasterizer)) {
	b := c.img.Bounds()
	r := vector.NewRasterizer(b.Dx(), b.Dy())
	path(r)
	r.Draw(c.img, b, image.NewUniform(col), image.Point{})
}

// roundRect é um retângulo de cantos arredondados.
func roundRect(r *vector.Rasterizer, x, y, w, h, rad float32) {
	k := float32(0.5523) * rad
	r.MoveTo(x+rad, y)
	r.LineTo(x+w-rad, y)
	r.CubeTo(x+w-rad+k, y, x+w, y+rad-k, x+w, y+rad)
	r.LineTo(x+w, y+h-rad)
	r.CubeTo(x+w, y+h-rad+k, x+w-rad+k, y+h, x+w-rad, y+h)
	r.LineTo(x+rad, y+h)
	r.CubeTo(x+rad-k, y+h, x, y+h-rad+k, x, y+h-rad)
	r.LineTo(x, y+rad)
	r.CubeTo(x, y+rad-k, x+rad-k, y, x+rad, y)
	r.ClosePath()
}

func circle(r *vector.Rasterizer, cx, cy, rad float32) {
	roundRect(r, cx-rad, cy-rad, 2*rad, 2*rad, rad)
}

// panel é um card do site: fundo, borda de 2 px e cantos de 22 px.
func (c *canvas) panel(x, y, w, h float32) {
	c.fillPath(line, func(r *vector.Rasterizer) { roundRect(r, x, y, w, h, 24) })
	c.fillPath(surface, func(r *vector.Rasterizer) { roundRect(r, x+2, y+2, w-4, h-4, 22) })
}

// text escreve s com o canto esquerdo da linha de base em (x, y).
func (c *canvas) text(s string, f font.Face, col color.Color, x, y int) {
	d := font.Drawer{Dst: c.img, Src: image.NewUniform(col), Face: f, Dot: fixed.P(x, y)}
	d.DrawString(s)
}

// width mede s na fonte f.
func width(s string, f font.Face) int { return font.MeasureString(f, s).Round() }

// centered escreve s centralizado em cx.
func (c *canvas) centered(s string, f font.Face, col color.Color, cx, y int) {
	c.text(s, f, col, cx-width(s, f)/2, y)
}

// fit corta s com "…" até caber em max pixels.
func fit(s string, f font.Face, max int) string {
	if width(s, f) <= max {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && width(string(r)+"…", f) > max {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// avatar desenha a foto num círculo com anel colorido. Sem foto, desenha as iniciais.
func (c *canvas) avatar(img image.Image, name string, cx, cy, rad float32, ring color.Color) {
	c.fillPath(ring, func(r *vector.Rasterizer) { circle(r, cx, cy, rad+7) })
	c.fillPath(bg, func(r *vector.Rasterizer) { circle(r, cx, cy, rad+2) })
	if img == nil {
		c.fillPath(line, func(r *vector.Rasterizer) { circle(r, cx, cy, rad) })
		f := face("title", float64(rad)*0.8)
		c.centered(initials(name), f, ink, int(cx), int(cy+rad*0.28))
		return
	}
	// Redimensiona a foto para o diâmetro e recorta pelo círculo.
	d := int(2 * rad)
	scaled := scale(img, d)
	mask := vector.NewRasterizer(d, d)
	circle(mask, rad, rad, rad)
	alpha := image.NewAlpha(image.Rect(0, 0, d, d))
	mask.Draw(alpha, alpha.Bounds(), image.Opaque, image.Point{})
	dst := image.Rect(int(cx-rad), int(cy-rad), int(cx-rad)+d, int(cy-rad)+d)
	draw.DrawMask(c.img, dst, scaled, image.Point{}, alpha, image.Point{}, draw.Over)
}

// scale reduz img para d×d pegando a média de cada bloco (bom o bastante para avatar).
func scale(src image.Image, d int) image.Image {
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, d, d))
	sw, sh := float64(b.Dx())/float64(d), float64(b.Dy())/float64(d)
	for y := 0; y < d; y++ {
		for x := 0; x < d; x++ {
			x0, y0 := b.Min.X+int(float64(x)*sw), b.Min.Y+int(float64(y)*sh)
			x1, y1 := b.Min.X+int(math.Ceil(float64(x+1)*sw)), b.Min.Y+int(math.Ceil(float64(y+1)*sh))
			var r, g, bb, n uint32
			for yy := y0; yy < y1 && yy < b.Max.Y; yy++ {
				for xx := x0; xx < x1 && xx < b.Max.X; xx++ {
					cr, cg, cb, _ := src.At(xx, yy).RGBA()
					r, g, bb, n = r+cr, g+cg, bb+cb, n+1
				}
			}
			if n == 0 {
				continue
			}
			out.Set(x, y, color.RGBA64{uint16(r / n), uint16(g / n), uint16(bb / n), 0xffff})
		}
	}
	return out
}

func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		for _, r := range w {
			out = append(out, r)
			break
		}
		if len(out) == 2 {
			break
		}
	}
	return strings.ToUpper(string(out))
}

func (c *canvas) png() ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, c.img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
