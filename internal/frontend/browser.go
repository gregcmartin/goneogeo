package frontend

import (
	"fmt"
	"image/color"
	"os"
	"strings"
	"time"

	"github.com/gregcmartin/goneogeo/internal/appdata"
	"github.com/gregcmartin/goneogeo/internal/neogeo"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type slotPreview struct {
	frame    *ebiten.Image
	caption  string
	occupied bool
}

type stateBrowser struct {
	slots   [9]slotPreview
	canvas  *ebiten.Image
	confirm bool
}

func (g *Game) preview(slot int) slotPreview {
	path, err := appdata.StatePath(g.opt.Game, slot)
	if err != nil {
		return slotPreview{caption: "Unavailable"}
	}
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return slotPreview{caption: "Empty"}
	}
	if err != nil {
		return slotPreview{caption: "Unreadable", occupied: true}
	}
	st, err := g.saves.Read(path)
	if err != nil {
		return slotPreview{caption: "Incompatible", occupied: true}
	}
	if len(st.Frame) == 0 {
		return slotPreview{caption: "Legacy save", occupied: true}
	}
	img := ebiten.NewImage(neogeo.ScreenWidth, neogeo.ScreenHeight)
	img.WritePixels(st.Frame)
	return slotPreview{frame: img, caption: info.ModTime().Format("02 Jan 06  15:04"), occupied: true}
}

func (g *Game) openBrowser() {
	g.flushAudio()
	g.osd = ""
	g.browser = &stateBrowser{canvas: ebiten.NewImage(600, 420)}
	for i := range g.browser.slots {
		g.browser.slots[i] = g.preview(i + 1)
	}
}

func (g *Game) closeBrowser() {
	for _, slot := range g.browser.slots {
		if slot.frame != nil {
			slot.frame.Deallocate()
		}
	}
	g.browser.canvas.Deallocate()
	g.browser = nil
}

func (g *Game) updateBrowser() {
	pressed := inpututil.IsKeyJustPressed
	b := g.browser
	move := 0
	switch {
	case pressed(ebiten.KeyEscape) || pressed(ebiten.KeyF10):
		g.closeBrowser()
		g.osd = ""
	case pressed(ebiten.KeyArrowLeft):
		move = -1
	case pressed(ebiten.KeyArrowRight):
		move = 1
	case pressed(ebiten.KeyArrowUp):
		move = -3
	case pressed(ebiten.KeyArrowDown):
		move = 3
	case pressed(ebiten.KeyF5):
		if !b.confirm && b.slots[g.slot-1].occupied {
			b.confirm = true
			g.osd = ""
		} else if g.saveState() {
			g.closeBrowser()
		}
	case pressed(ebiten.KeyEnter) || pressed(ebiten.KeyF8):
		b.confirm = false
		if g.loadState() {
			g.waitForEnterRelease = pressed(ebiten.KeyEnter)
			g.closeBrowser()
		}
	}
	if move != 0 {
		g.slot = (g.slot-1+move+9)%9 + 1
		b.confirm = false
		g.osd = ""
	}
}

func (g *Game) drawBrowser(dst *ebiten.Image) {
	b := g.browser
	panel := b.canvas
	panel.Fill(ink)
	label(panel, "SAVE STATES", 42, 13, 2, paper)
	game := strings.ToUpper(g.opt.Game)
	label(panel, game, 558-8*len(game), 17, 1, cyan)
	for i, slot := range b.slots {
		x, y := 42+178*(i%3), 42+121*(i/3)
		edge, fg := color.RGBA{46, 59, 86, 255}, paper
		if i+1 == g.slot {
			edge, fg = accent, ink
		}
		block(panel, x-3, y-3, 166, 118, edge)
		block(panel, x, y, 160, 112, color.RGBA{23, 32, 53, 255})
		if slot.frame != nil {
			op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
			op.GeoM.Scale(0.5, 0.5)
			op.GeoM.Translate(float64(x), float64(y))
			panel.DrawImage(slot.frame, op)
			block(panel, x, y+96, 160, 16, ink)
			label(panel, slot.caption, x+16, y+100, 1, paper)
		} else {
			label(panel, slot.caption, x+80-len(slot.caption)*4, y+52, 1, color.RGBA{152, 174, 204, 255})
		}
		block(panel, x, y, 24, 17, edge)
		label(panel, fmt.Sprintf("%02d", i+1), x+4, y+4, 1, fg)
	}
	hint, c := "ARROWS Move    F5 Save    ENTER Load    ESC Back", cyan
	if b.confirm {
		hint, c = fmt.Sprintf("Press F5 again to replace slot %d", g.slot), accent
	}
	if g.osd != "" && time.Now().Before(g.osdExpiry) {
		hint, c = g.osd, accent
	}
	label(panel, hint, 300-4*len(hint), 403, 1, c)
	w, h := float64(dst.Bounds().Dx()), float64(dst.Bounds().Dy())
	scale := min(w/600, h/420)
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterPixelated}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate((w-600*scale)/2, (h-420*scale)/2)
	dst.DrawImage(panel, op)
}
