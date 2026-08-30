package frontend

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
)

// debugPrint draws the overlay text. Wrapped so the overlay has one call site.
func debugPrint(dst *ebiten.Image, msg string) {
	ebitenutil.DebugPrint(dst, msg)
}
