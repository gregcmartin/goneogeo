package neogeo

import (
	"encoding/binary"
	"math/bits"
)

// Video implements the LSPC sprite/fix-layer generator and the colour DAC.
//
// The sprite hardware draws 381 vertical strips of up to 32 16x16 tiles each,
// with independent horizontal and vertical shrinking. Sprites are parsed into
// a per-line list at the start of every scanline and rendered one line later,
// which is what makes mid-frame VRAM changes behave the way games expect.
type Video struct {
	VRAM    [0x8800]uint16
	Palette [2][0x1000]uint16

	paletteBank  int
	screenShadow bool

	vramOffset  uint16
	vramReadBuf uint16
	vramModulo  uint16

	autoAnimSpeed        uint8
	autoAnimDisabled     bool
	autoAnimCounter      uint8
	autoAnimFrameCounter uint8

	// FixedLayerSource selects the cartridge S ROM over the BIOS SFIX font.
	FixedLayerSource bool
	// FixBankType is 0 for normal carts, 1 for Garou/Metal Slug 3 style line
	// banking and 2 for the KOF2000 scheme.
	FixBankType int

	spriteRows []uint64 // one packed 16-pixel row per word
	spriteMask uint32
	FixCart    []uint8
	FixBios    []uint8
	ZoomY      []uint8 // the 000-lo.lo shrink lookup table

	// Frame is the visible 320x224 image as RGBA.
	Frame []uint8

	pens   [2][0x1000]uint32 // [shadow][index]
	lookup [32][4]uint8      // resistor DAC, indexed by level then dark/shadow
}

// Screen timing, all derived from the 24MHz master clock.
const (
	MasterClock = 24000000
	CPUClock    = MasterClock / 2 // 12MHz 68000
	AudioClock  = MasterClock / 6 // 4MHz Z80
	YMClock     = MasterClock / 3 // 8MHz YM2610
	PixelClock  = MasterClock / 4 // 6MHz

	HTotal  = 0x180 // 384
	HBEnd   = 0x01e // first visible column
	HBStart = 0x15e
	VTotal  = 0x108 // 264
	VBEnd   = 0x010 // first visible line
	VBStart = 0x0f0
	VSStart = 0x100

	ScreenWidth  = HBStart - HBEnd // 320
	ScreenHeight = VBStart - VBEnd // 224

	maxSpritesPerScreen = 381
	maxSpritesPerLine   = 96
)

// zoomXTable is the horizontal shrink pattern, verified against hardware.
// Each entry is a 16 bit mask consumed MSB first.
var zoomXTable = [16]uint16{
	0x0080, 0x0880, 0x0888, 0x2888, 0x288a, 0x2a8a, 0x2aaa, 0xaaaa,
	0xaaea, 0xbaea, 0xbaeb, 0xbbeb, 0xbbef, 0xfbef, 0xfbff, 0xffff,
}

// NewVideo allocates the frame buffer and builds the colour lookup.
func NewVideo() *Video {
	v := &Video{Frame: make([]uint8, ScreenWidth*ScreenHeight*4)}
	v.buildColorLookup()
	v.rebuildPens()
	return v
}

// buildColorLookup models the 5 bit resistor ladder feeding the video DAC.
// The "dark" bit and the screen shadow signal each switch in a pulldown
// resistor, which is why they darken rather than simply scaling the value.
func (v *Video) buildColorLookup() {
	resistances := [5]float64{3900, 2200, 1000, 470, 220}
	pulldowns := [4]float64{
		0,                          // normal
		8200,                       // dark bit
		150,                        // screen shadow
		1.0 / (1.0/8200 + 1.0/150), // both
	}

	var gSum float64
	for _, r := range resistances {
		gSum += 1 / r
	}

	for variant, pd := range pulldowns {
		total := gSum
		if pd != 0 {
			total += 1 / pd
		}
		for level := 0; level < 32; level++ {
			var g float64
			for bit := 0; bit < 5; bit++ {
				if level&(1<<uint(bit)) != 0 {
					g += 1 / resistances[bit]
				}
			}
			val := 255 * g / total
			if val > 255 {
				val = 255
			}
			v.lookup[level][variant] = uint8(val + 0.5)
		}
	}
}

// SetSpriteROM converts the four bitplanes once at load time. Each row
// occupies the same eight bytes as in the ROM, low nibble first. The left
// and right halves of each tile are stored in reverse order in the ROM.
func (v *Video) SetSpriteROM(data []byte) {
	size := 256
	for size < len(data) {
		size <<= 1
	}
	v.spriteRows = make([]uint64, size/8)
	v.spriteMask = uint32(len(v.spriteRows) - 1)

	var spread [256]uint32
	for i := range spread {
		for bit := 0; bit < 8; bit++ {
			spread[i] |= uint32(i>>bit&1) << (4 * bit)
		}
	}
	for i := 0; i+4 <= len(data); i += 4 {
		b := data[i : i+4]
		pixels := spread[b[0]] | spread[b[2]]<<1 | spread[b[1]]<<2 | spread[b[3]]<<3
		row := (i/128)*16 + i/4%16
		if i&64 == 0 {
			v.spriteRows[row] = uint64(pixels) << 32
		} else {
			v.spriteRows[row] |= uint64(pixels)
		}
	}
}

// --- palette --------------------------------------------------------------

func (v *Video) penColor(data uint16, shadow bool) uint32 {
	variant := int(data >> 15)
	if shadow {
		variant += 2
	}
	r := int((data>>14)&0x01 | (data>>7)&0x1e)
	g := int((data>>13)&0x01 | (data>>3)&0x1e)
	b := int((data>>12)&0x01 | (data<<1)&0x1e)
	return uint32(v.lookup[r][variant])<<24 |
		uint32(v.lookup[g][variant])<<16 |
		uint32(v.lookup[b][variant])<<8 | 0xff
}

func (v *Video) updatePen(bank, idx int) {
	data := v.Palette[bank][idx]
	v.pens[0][idx] = v.penColor(data, false)
	v.pens[1][idx] = v.penColor(data, true)
}

// rebuildPens recomputes the active bank's colours.
func (v *Video) rebuildPens() {
	for i := 0; i < 0x1000; i++ {
		data := v.Palette[v.paletteBank][i]
		v.pens[0][i] = v.penColor(data, false)
		v.pens[1][i] = v.penColor(data, true)
	}
}

// SetPaletteBank switches between the two colour banks.
func (v *Video) SetPaletteBank(bank int) {
	if bank != v.paletteBank {
		v.paletteBank = bank
		v.rebuildPens()
	}
}

// SetScreenShadow enables the global shadow pulldown.
func (v *Video) SetScreenShadow(on bool) { v.screenShadow = on }

func (v *Video) shadowIdx() int {
	if v.screenShadow {
		return 1
	}
	return 0
}

// PaletteRead returns a word of the active palette bank.
func (v *Video) PaletteRead(offset uint32) uint16 {
	return v.Palette[v.paletteBank][offset&0xfff]
}

// PaletteWrite updates a word of the active palette bank.
func (v *Video) PaletteWrite(offset uint32, data uint16, mask uint16) {
	idx := offset & 0xfff
	cur := v.Palette[v.paletteBank][idx]
	nv := cur&^mask | data&mask
	if nv == cur {
		return
	}
	v.Palette[v.paletteBank][idx] = nv
	v.updatePen(v.paletteBank, int(idx))
}

// --- video registers ------------------------------------------------------

func (v *Video) setVRAMOffset(data uint16) {
	if data&0x8000 != 0 {
		v.vramOffset = data & 0x87ff
	} else {
		v.vramOffset = data
	}
	v.vramReadBuf = v.VRAM[v.vramOffset]
}

func (v *Video) setVRAMData(data uint16) {
	v.VRAM[v.vramOffset] = data
	// A15 is not affected by the auto increment.
	v.setVRAMOffset(v.vramOffset&0x8000 | (v.vramOffset+v.vramModulo)&0x7fff)
}

// ReadRegister handles reads from $3C0000-$3C0007.
func (v *Video) ReadRegister(offset uint32, vpos int) uint16 {
	switch offset & 3 {
	case 0, 1:
		return v.vramReadBuf
	case 2:
		return v.vramModulo
	default:
		// AAAA AAAA A??? BCCC : raster counter, PAL flag, animation counter
		counter := vpos + 0x100
		if counter >= 0x200 {
			counter -= VTotal
		}
		return uint16(counter)<<7 | uint16(v.autoAnimCounter&7)
	}
}

// WriteRegister handles writes to $3C0000-$3C000F. irqCtl and the display
// counter are owned by the system, so those offsets are handled by the caller.
func (v *Video) WriteRegister(offset uint32, data uint16) {
	switch offset & 7 {
	case 0:
		v.setVRAMOffset(data)
	case 1:
		v.setVRAMData(data)
	case 2:
		v.vramModulo = data
	case 3:
		v.autoAnimSpeed = uint8(data >> 8)
		v.autoAnimDisabled = data&0x0008 != 0
	}
}

// TickAutoAnimation advances the auto-animation counter once per frame.
func (v *Video) TickAutoAnimation() {
	if v.autoAnimFrameCounter == 0 {
		v.autoAnimFrameCounter = v.autoAnimSpeed
		v.autoAnimCounter++
	} else {
		v.autoAnimFrameCounter--
	}
}

// --- rendering ------------------------------------------------------------

func spriteOnScanline(scanline, y, rows int) bool {
	// Nine-bit coordinates wrap at 512. Zero rows hide the strip, and
	// 32 or more cover every possible relative line.
	return (scanline-y)&0x1ff < rows*0x10
}

// ParseSprites latches which sprites appear on a scanline into the hardware's
// per-line list, which lives in the upper VRAM area.
func (v *Video) ParseSprites(scanline int) {
	base := 0x8600
	if scanline&1 != 0 {
		base = 0x8680
	}
	visible := false
	active := 0

	for n := 0; n < maxSpritesPerScreen; n++ {
		yControl := v.VRAM[0x8200|n]
		if yControl&0x40 == 0 {
			visible = spriteOnScanline(scanline, 0x200-int(yControl>>7), int(yControl&0x3f))
		}
		if !visible {
			continue
		}
		v.VRAM[base+active] = uint16(n)
		active++
		if active == maxSpritesPerLine {
			break
		}
	}
	clear(v.VRAM[base+active : base+maxSpritesPerLine+1])
}

// DrawLine renders one raster line into the frame buffer.
func (v *Video) DrawLine(scanline int) {
	if scanline < VBEnd || scanline >= VBStart {
		return
	}
	row := scanline - VBEnd
	line := v.Frame[row*ScreenWidth*4 : (row+1)*ScreenWidth*4]

	pens := &v.pens[v.shadowIdx()]

	// Backdrop first: the last pen of the bank.
	bg := pens[0xfff]
	for i := 0; i < len(line); i += 4 {
		binary.BigEndian.PutUint32(line[i:], bg)
	}

	if len(v.spriteRows) != 0 {
		v.drawSprites(line, pens, scanline)
	}
	v.drawFixed(line, pens, scanline)
}

func (v *Video) drawSprites(line []uint8, pens *[0x1000]uint32, scanline int) {
	base := 0x8600
	if scanline&1 != 0 {
		base = 0x8680
	}

	// Only draw up to the last non-zero list entry, plus one.
	last := maxSpritesPerLine - 1
	for ; last >= 0; last-- {
		if v.VRAM[base+last] != 0 {
			break
		}
	}
	if last != maxSpritesPerLine-1 {
		last++
	}

	x, y, rows, zoomY, zoomX := 0, 0, 0, 0, 0

	for i := 0; i <= last; i++ {
		n := int(v.VRAM[base+i] & 0x01ff)
		yControl := v.VRAM[0x8200|n]
		zoomControl := v.VRAM[0x8000|n]

		if yControl&0x40 != 0 {
			// Chained to the previous sprite: continue horizontally.
			x = (x + zoomX + 1) & 0x01ff
			zoomX = int(zoomControl>>8) & 0x0f
		} else {
			y = 0x200 - int(yControl>>7)
			x = int(v.VRAM[0x8400|n] >> 7)
			zoomY = int(zoomControl & 0xff)
			zoomX = int(zoomControl>>8) & 0x0f
			rows = int(yControl & 0x3f)
		}

		if x >= 0x140 && x <= 0x1f0 {
			continue
		}
		if !spriteOnScanline(scanline, y, rows) {
			continue
		}

		spriteLine := (scanline - y) & 0x1ff
		zoomLine := spriteLine & 0xff
		invert := spriteLine&0x100 != 0
		if invert {
			zoomLine ^= 0xff
		}

		if rows > 0x20 {
			// Tall sprites bounce through the shrink table.
			zoomLine %= (zoomY + 1) << 1
			if zoomLine > zoomY {
				zoomLine = ((zoomY + 1) << 1) - 1 - zoomLine
				invert = !invert
			}
		}

		yt := v.ZoomY[(zoomY<<8)|zoomLine]
		spriteY := int(yt & 0x0f)
		tile := int(yt >> 4)
		if invert {
			spriteY ^= 0x0f
			tile ^= 0x1f
		}

		attrOffs := n<<6 | tile<<1
		attr := v.VRAM[attrOffs+1]
		code := uint32(attr&0x00f0)<<12 | uint32(v.VRAM[attrOffs])

		if !v.autoAnimDisabled {
			if attr&0x0008 != 0 {
				code = code&^0x07 | uint32(v.autoAnimCounter&0x07)
			} else if attr&0x0004 != 0 {
				code = code&^0x03 | uint32(v.autoAnimCounter&0x03)
			}
		}
		if attr&0x0002 != 0 { // vertical flip
			spriteY ^= 0x0f
		}

		pixels := v.spriteRows[(code<<4|uint32(spriteY))&v.spriteMask]
		if pixels == 0 {
			continue
		}
		if attr&1 != 0 {
			// A horizontal flip reverses bytes and swaps their nibbles.
			pixels = bits.ReverseBytes64(pixels)
			const low = 0x0f0f0f0f0f0f0f0f
			pixels = (pixels&low)<<4 | (pixels>>4)&low
		}
		palBase := int(attr>>8) << 4
		palette := (*[16]uint32)(pens[palBase:])
		if zoomX == 15 && x <= ScreenWidth-16 {
			// Unclipped, full-width rows need no shrink test or wrapping.
			dst := line[x*4 : x*4+64]
			for i := 0; i < 64; i += 4 {
				if p := pixels & 15; p != 0 {
					binary.BigEndian.PutUint32(dst[i:], palette[p])
				}
				pixels >>= 4
			}
			continue
		}

		px := x
		if px > 0x1f0 {
			px -= 0x200
		}
		for mask := zoomXTable[zoomX]; mask != 0; mask <<= 1 {
			if mask&0x8000 != 0 {
				if p := pixels & 15; p != 0 && uint(px) < ScreenWidth {
					binary.BigEndian.PutUint32(line[px*4:], palette[p])
				}
				px++
			}
			pixels >>= 4
		}
	}
}

// pixOffsets is the order the four bytes of a fix tile row are fetched in.
var pixOffsets = [4]uint32{0x10, 0x18, 0x00, 0x08}

func (v *Video) drawFixed(line []uint8, pens *[0x1000]uint32, scanline int) {
	gfx := v.FixBios
	if v.FixedLayerSource && len(v.FixCart) > 0 {
		gfx = v.FixCart
	}
	if len(gfx) == 0 {
		return
	}
	mask := uint32(len(gfx) - 1)
	banked := v.FixedLayerSource && mask > 0x1ffff

	var garou [34]int
	if banked && v.FixBankType == 1 {
		bank, k, y := 0, 0, 0
		for y < 32 {
			if v.VRAM[0x7500+k] == 0x0200 && v.VRAM[0x7580+k]&0xff00 == 0xff00 {
				bank = int(v.VRAM[0x7580+k] & 3)
				garou[y] = bank
				y++
			}
			if y < 34 {
				garou[y] = bank
			}
			y++
			k += 2
		}
	}

	src := 0x7000 | (scanline >> 3)
	px := 0
	for col := 0; col < 40; col++ {
		word := v.VRAM[src]
		code := uint32(word & 0x0fff)

		if banked {
			y := scanline >> 3
			switch v.FixBankType {
			case 1:
				code += 0x1000 * uint32(garou[(y-2)&31]^3)
			case 2:
				sel := (v.VRAM[0x7500+((y-1)&31)+32*(col/6)] >> uint((5-(col%6))*2)) & 3
				code += 0x1000 * uint32(sel^3)
			}
		}

		off := (code<<5 | uint32(scanline&7)) & mask
		palBase := int(word>>12) << 4

		for i := 0; i < 4; i++ {
			b := gfx[(off+pixOffsets[i])&mask]
			if b&0x0f != 0 {
				binary.BigEndian.PutUint32(line[px*4:], pens[palBase|int(b&0x0f)])
			}
			px++
			if b&0xf0 != 0 {
				binary.BigEndian.PutUint32(line[px*4:], pens[palBase|int(b>>4)])
			}
			px++
		}
		src += 0x20
	}
}
