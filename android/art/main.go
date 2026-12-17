// Render the launcher art using goneo's built-in bitmap type.
package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"

	"github.com/gregcmartin/goneogeo/internal/neogeo"
)

func main() {
	ink := color.RGBA{12, 17, 32, 255}
	aqua := color.RGBA{78, 224, 207, 255}
	gold := color.RGBA{255, 190, 62, 255}
	paper := color.RGBA{240, 245, 255, 255}
	var img *image.RGBA
	rect := func(x, y, w, h int, c color.RGBA) {
		draw.Draw(img, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
	}
	label := func(s string, x, y, k int, c color.RGBA) {
		for _, r := range s {
			for row, bits := range neogeo.FontGlyph(r) {
				for i := 0; i < 8; i++ {
					if bits&(128>>i) != 0 {
						rect(x+i*k, y+row*k, k, k, c)
					}
				}
			}
			x += 8 * k
		}
	}
	save := func(name string) {
		f, err := os.Create(filepath.Join(os.Args[1], name+".png"))
		if err != nil {
			panic(err)
		}
		if err = png.Encode(f, img); err != nil {
			panic(err)
		}
		if err = f.Close(); err != nil {
			panic(err)
		}
	}
	img = image.NewRGBA(image.Rect(0, 0, 160, 160))
	rect(0, 0, 160, 160, ink)
	label("G", 32, 30, 14, aqua)
	rect(118, 104, 18, 24, gold)
	save("icon")
	img = image.NewRGBA(image.Rect(0, 0, 320, 180))
	rect(0, 0, 320, 180, ink)
	for i := 0; i < 3; i++ {
		for j := 0; j < 5; j++ {
			rect(131+i*22-j*2, 27+j*3, 12, 3, gold)
		}
	}
	label("GO", 23, 60, 7, aqua)
	label("NEO", 135, 60, 7, paper)
	subtitle := "NEO GEO"
	if os.Args[2] == "baja" {
		subtitle = "BAJA TOUR"
	}
	label(subtitle, 160-len(subtitle)*12, 132, 3, gold)
	save("banner")
}
