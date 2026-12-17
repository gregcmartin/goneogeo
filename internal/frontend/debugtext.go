package frontend

import (
	"image"
	"image/color"
	"strings"

	"github.com/gregcmartin/goneogeo/internal/neogeo"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// Use the same small pixel font as the open BIOS, tinted per label.
var glyphs = func() [128]*ebiten.Image {
	var out [128]*ebiten.Image
	atlas := image.NewRGBA(image.Rect(0, 0, 128*8, 8))
	for r := ' '; r <= '~'; r++ {
		for y, row := range neogeo.FontGlyph(r) {
			for x := 0; x < 8; x++ {
				if row&(128>>x) != 0 {
					atlas.Set(int(r)*8+x, y, color.White)
				}
			}
		}
	}
	texture := ebiten.NewImageFromImage(atlas)
	for i := range out {
		out[i] = texture.SubImage(image.Rect(i*8, 0, i*8+8, 8)).(*ebiten.Image)
	}
	return out
}()

var (
	ink    = color.RGBA{12, 17, 32, 255}
	paper  = color.RGBA{240, 245, 255, 255}
	accent = color.RGBA{255, 190, 62, 255}
	cyan   = color.RGBA{78, 224, 207, 255}
)

func label(dst *ebiten.Image, text string, x, y, scale int, c color.RGBA) {
	op := &ebiten.DrawImageOptions{}
	op.ColorScale.ScaleWithColor(c)
	for _, r := range text {
		if r < ' ' || r > '~' {
			r = '?'
		}
		if r != ' ' {
			op.GeoM.Reset()
			op.GeoM.Scale(float64(scale), float64(scale))
			op.GeoM.Translate(float64(x), float64(y))
			dst.DrawImage(glyphs[r], op)
		}
		x += 8 * scale
	}
}

func block(dst *ebiten.Image, x, y, w, h int, c color.RGBA) {
	vector.FillRect(dst, float32(x), float32(y), float32(w), float32(h), c, false)
}

func debugPrint(dst *ebiten.Image, msg string) {
	scale := max(1, min(dst.Bounds().Dx()/560, dst.Bounds().Dy()/392))
	width := (dst.Bounds().Dx()/scale - 22) / 8
	if width <= 0 {
		return
	}
	y := 6
	for _, line := range strings.Split(msg, "\n") {
		if len(line) > width {
			line = line[:width]
		}
		block(dst, 6*scale, y*scale, (len(line)*8+10)*scale, 14*scale, ink)
		block(dst, 6*scale, y*scale, 2*scale, 14*scale, cyan)
		label(dst, line, 12*scale, (y+3)*scale, scale, paper)
		y += 14
	}
}
