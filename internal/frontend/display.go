package frontend

import (
	_ "embed"
	"fmt"
	"image"
	"image/png"
	"io"
	"time"

	"github.com/gregcmartin/goneogeo/internal/appdata"
	"github.com/gregcmartin/goneogeo/internal/neogeo"
	"github.com/hajimehoshi/ebiten/v2"
)

//go:embed scale2x.go
var scaleSource []byte

// Only the native framebuffer crosses the CPU/GPU boundary. Keep the
// intermediates for reuse and don't upload duplicates on high-refresh
// displays or when paused.
type display struct {
	native *ebiten.Image
	passes [2]*ebiten.Image
	shader *ebiten.Shader
	cached *ebiten.Image
}

func (d *display) frame(pixels []byte, factor int) *ebiten.Image {
	if d.cached != nil && d.cached.Bounds().Dx() == neogeo.ScreenWidth*factor {
		return d.cached
	}
	if d.native == nil {
		d.native = ebiten.NewImage(neogeo.ScreenWidth, neogeo.ScreenHeight)
	}
	d.native.WritePixels(pixels)
	src := d.native
	for i := 0; 1<<i < factor; i++ {
		w, h := src.Bounds().Dx(), src.Bounds().Dy()
		if d.passes[i] == nil {
			d.passes[i] = ebiten.NewImage(w*2, h*2)
		}
		op := &ebiten.DrawRectShaderOptions{Blend: ebiten.BlendCopy}
		op.GeoM.Scale(2, 2)
		op.Images[0] = src
		d.passes[i].DrawRectShader(w, h, d.shader, op)
		src = d.passes[i]
	}
	d.cached = src
	return src
}

func (g *Game) cycleUpscale() {
	if g.display.shader == nil {
		g.note("upscaling unavailable")
		return
	}
	g.cfg.Upscale *= 2
	if g.cfg.Upscale > 4 {
		g.cfg.Upscale = 1
	}
	g.dirty = true
	g.note("%s   %dx%d", g.filterName(), neogeo.ScreenWidth*g.cfg.Upscale, neogeo.ScreenHeight*g.cfg.Upscale)
}

func (g *Game) filterName() string {
	if g.cfg.Upscale == 1 {
		return "native"
	}
	return fmt.Sprintf("Scale%dx", g.cfg.Upscale)
}

// Screenshots use the same GPU result as the display before letterboxing
// and overlays, independent of the window size.
func (g *Game) screenshot() {
	name := fmt.Sprintf("%s-%s.png", g.opt.Game, time.Now().Format("20060102-150405.000"))
	path, err := appdata.ScreenshotPath(name)
	if err == nil {
		frame := g.display.frame(g.sys.Frame(), g.cfg.Upscale)
		img := image.NewRGBA(frame.Bounds())
		frame.ReadPixels(img.Pix)
		err = appdata.AtomicWrite(path, func(w io.Writer) error {
			enc := png.Encoder{CompressionLevel: png.BestSpeed}
			return enc.Encode(w, img)
		})
	}
	if err != nil {
		g.note("screenshot failed: %v", err)
		return
	}
	g.note("saved %s", name)
}

func (g *Game) drawFrame(dst *ebiten.Image) {
	src := g.display.frame(g.sys.Frame(), g.cfg.Upscale)
	sw, sh := float64(dst.Bounds().Dx()), float64(dst.Bounds().Dy())
	scale := min(sw/neogeo.ScreenWidth, sh/neogeo.ScreenHeight)
	if g.cfg.IntegerZoom && scale >= 1 {
		scale = float64(int(scale))
	}
	ratio := scale / float64(g.cfg.Upscale)
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(ratio, ratio)
	op.GeoM.Translate((sw-neogeo.ScreenWidth*scale)/2, (sh-neogeo.ScreenHeight*scale)/2)
	if ratio < 1 {
		op.Filter = ebiten.FilterLinear
	} else if ratio != float64(int(ratio)) {
		op.Filter = ebiten.FilterPixelated
	}
	dst.DrawImage(src, op)
}
