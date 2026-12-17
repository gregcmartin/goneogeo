package neogeo

import (
	"encoding/binary"
	"math/rand"
	"testing"
)

func TestRenderedSpriteRows(t *testing.T) {
	v := NewVideo()
	rom := make([]byte, 3*128)
	rand.New(rand.NewSource(12)).Read(rom)
	v.SetSpriteROM(rom)
	v.ZoomY = GenerateZoomTable()
	for i := 1; i < 16; i++ {
		v.PaletteWrite(uint32(i), uint16(i), 0xffff)
	}
	v.VRAM[0x8201] = uint16(512-VBEnd)<<7 | 1
	v.VRAM[64] = 2

	// Compare packed rows to a direct bitplane decoder, including the
	// full-width path, both flips, shrink masks, clipping and wrapping.
	for zoom, pattern := range zoomXTable {
		v.VRAM[0x8001] = uint16(zoom)<<8 | 255
		for flip := 0; flip < 4; flip++ {
			v.VRAM[65] = uint16(flip)
			for _, x := range []int{0, 93, 304, 315, 320, 496, 497, 510} {
				v.VRAM[0x8401] = uint16(x) << 7
				for y := 0; y < 16; y++ {
					v.ParseSprites(VBEnd + y)
					v.DrawLine(VBEnd + y)
					var expected [ScreenWidth]uint32
					for i := range expected {
						expected[i] = 0xff
					}
					px := x
					for k := 0; k < 16; k++ {
						if pattern&(0x8000>>k) == 0 {
							continue
						}
						sx, sy := k, y
						if flip&1 != 0 {
							sx = 15 - sx
						}
						if flip&2 != 0 {
							sy = 15 - sy
						}
						offset := 2*128 + sy*4
						if sx < 8 {
							offset += 64
						}
						var pen int
						for bit, plane := range []int{0, 2, 1, 3} {
							pen |= int(rom[offset+plane]>>(sx%8)&1) << bit
						}
						if px < ScreenWidth && pen != 0 {
							expected[px] = v.pens[0][pen]
						}
						px = (px + 1) & 511
					}
					for i, want := range expected {
						if got := binary.BigEndian.Uint32(v.Frame[(y*ScreenWidth+i)*4:]); got != want {
							t.Fatalf("zoom=%d flip=%d x=%d y=%d column=%d: %08x want %08x", zoom, flip, x, y, i, got, want)
						}
					}
				}
			}
		}
	}
}

func TestNoPhantomSpriteZero(t *testing.T) {
	v := NewVideo()
	v.ZoomY = GenerateZoomTable()
	rom := make([]byte, 256)
	for i := range rom {
		rom[i] = 255
	}
	v.SetSpriteROM(rom)
	v.PaletteWrite(15, 0x7fff, 0xffff)
	v.VRAM[0x8000] = 0xfff
	v.ParseSprites(VBEnd)
	v.DrawLine(VBEnd)
	if v.Frame[0] != 0 {
		t.Fatal("zero-height sprite leaked into empty list")
	}
}

func BenchmarkSpriteFrame(b *testing.B) {
	v := NewVideo()
	v.ZoomY = GenerateZoomTable()
	rom := make([]byte, 4096)
	rand.New(rand.NewSource(7)).Read(rom)
	v.SetSpriteROM(rom)
	for n := 1; n <= maxSpritesPerLine; n++ {
		v.VRAM[0x8200+n] = 32
		v.VRAM[0x8000+n] = 0xfff
		v.VRAM[0x8400+n] = uint16(n*16%ScreenWidth) << 7
		for i := 0; i < 32; i++ {
			v.VRAM[64*n+i*2] = uint16(n + i)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for y := VBEnd; y < VBStart; y++ {
			v.ParseSprites(y)
			v.DrawLine(y)
		}
	}
}
