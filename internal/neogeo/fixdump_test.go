package neogeo

import (
	"strings"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

// TestFixMap dumps the fix layer tile map so the layout can be checked
// against what the BIOS intended to draw.
func TestFixMap(t *testing.T) {
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	set, _ := romset.Open(*cartFlag)
	bios, _ := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}
	for f := 0; f < *framesArg; f++ {
		sys.RunFrame()
	}

	// The map is column-major: address = 0x7000 + col*32 + row.
	t.Logf("fix map read as column-major (address = 0x7000 + col*32 + row):")
	for row := 0; row < 32; row++ {
		var b strings.Builder
		for col := 0; col < 40; col++ {
			code := sys.Video.VRAM[0x7000+col*32+row] & 0x0fff
			b.WriteByte(glyph(code))
		}
		t.Logf("  %2d |%s|", row, b.String())
	}
	t.Logf("fix map read as row-major (address = 0x7000 + row*32 + col):")
	for row := 0; row < 24; row++ {
		var b strings.Builder
		for col := 0; col < 32; col++ {
			code := sys.Video.VRAM[0x7000+row*32+col] & 0x0fff
			b.WriteByte(glyph(code))
		}
		t.Logf("  %2d |%s|", row, b.String())
	}
}

// glyph maps a tile number to a printable character. The BIOS font puts
// ASCII at the obvious place, so most text shows up directly.
func glyph(code uint16) byte {
	switch {
	case code == 0 || code == 0xff:
		return '.'
	case code >= 0x20 && code < 0x7f:
		return byte(code)
	default:
		return '#'
	}
}
