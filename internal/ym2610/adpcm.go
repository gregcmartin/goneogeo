package ym2610

// adpcmASteps is the OKI-style step size table used by the ADPCM-A channels.
var adpcmASteps = [49]uint16{
	16, 17, 19, 21, 23, 25, 28,
	31, 34, 37, 41, 45, 50, 55,
	60, 66, 73, 80, 88, 97, 107,
	118, 130, 143, 157, 173, 190, 209,
	230, 253, 279, 307, 337, 371, 408,
	449, 494, 544, 598, 658, 724, 796,
	876, 963, 1060, 1166, 1282, 1411, 1552,
}

var adpcmAStepInc = [8]int8{-1, -1, -1, -1, 2, 5, 7, 9}

// adpcmBStepScale scales the ADPCM-B step size: 0.9x four times then 1.2,
// 1.6, 2.0 and 2.4.
var adpcmBStepScale = [8]uint8{57, 57, 57, 57, 77, 102, 128, 153}

const (
	adpcmBStepMin = 127
	adpcmBStepMax = 24576
)

// adpcmAChannel is one of the six fixed-rate sample channels.
type adpcmAChannel struct {
	e *adpcmAEngine
	n int

	playing     bool
	curAddress  uint32
	curNibble   int
	curByte     uint8
	accumulator int32
	stepIndex   int
}

func (c *adpcmAChannel) start() uint32 {
	return uint32(c.e.reg(0x10+c.n))<<8 | uint32(c.e.reg(0x18+c.n))<<16
}

func (c *adpcmAChannel) end() uint32 {
	return uint32(c.e.reg(0x20+c.n))<<8 | uint32(c.e.reg(0x28+c.n))<<16 | 0xff
}

func (c *adpcmAChannel) keyOn() {
	c.playing = true
	c.curAddress = c.start()
	c.curNibble = 0
	c.curByte = 0
	c.accumulator = 0
	c.stepIndex = 0
}

func (c *adpcmAChannel) keyOff() { c.playing = false }

// clock advances one ADPCM-A sample and reports whether the channel ended.
func (c *adpcmAChannel) clock() bool {
	if !c.playing {
		return false
	}
	var data uint8
	if c.curNibble == 0 {
		if c.curAddress > c.end() {
			c.playing = false
			c.accumulator = 0
			return true
		}
		c.curByte = c.e.romByte(c.curAddress)
		c.curAddress++
		data = c.curByte >> 4
		c.curNibble = 1
	} else {
		data = c.curByte & 0x0f
		c.curNibble = 0
	}

	delta := (2*int32(data&7) + 1) * int32(adpcmASteps[c.stepIndex]) / 8
	if data&8 != 0 {
		delta = -delta
	}
	// The 12-bit accumulator wraps, matching the MSM5205 lineage.
	c.accumulator = (c.accumulator + delta) & 0xfff

	c.stepIndex += int(adpcmAStepInc[data&7])
	if c.stepIndex < 0 {
		c.stepIndex = 0
	} else if c.stepIndex > 48 {
		c.stepIndex = 48
	}
	return false
}

// output adds the channel to the mix, applying its own and the global level.
func (c *adpcmAChannel) output(l, r *int32) {
	if !c.playing {
		return
	}
	pan := c.e.reg(0x08 + c.n)
	// The per-channel instrument level and the global total level combine
	// into a single attenuation, which the chip turns into a multiply and a
	// shift rather than a table lookup.
	vol := int32(pan&0x1f^0x1f) + int32(c.e.reg(0x01)&0x3f^0x3f)
	if vol >= 63 {
		return
	}
	mul := 15 - (vol & 7)
	shift := uint(4 + 1 + (vol >> 3))

	// The accumulator is 12 bits; shifting up sign extends it, and the
	// matching downshift is folded into shift.
	value := int32(int16(uint16(c.accumulator)<<4)) * mul >> shift
	value &^= 3

	if pan&0x80 != 0 {
		*l += value
	}
	if pan&0x40 != 0 {
		*r += value
	}
}

// adpcmAEngine holds the six ADPCM-A channels.
type adpcmAEngine struct {
	c        *Chip
	channels [6]adpcmAChannel
}

func (e *adpcmAEngine) init(c *Chip) {
	e.c = c
	for i := range e.channels {
		e.channels[i].e = e
		e.channels[i].n = i
	}
}

func (e *adpcmAEngine) reg(i int) uint8 { return e.c.regs[1][i] }

func (e *adpcmAEngine) romByte(addr uint32) uint8 {
	rom := e.c.ROMA
	if len(rom) == 0 {
		return 0
	}
	return rom[addr%uint32(len(rom))]
}

// write handles a register in the ADPCM-A block.
func (e *adpcmAEngine) write(reg uint8, v uint8) {
	if reg != 0x00 {
		return
	}
	if v&0x80 != 0 { // dump: key off the selected channels
		for i := 0; i < 6; i++ {
			if v>>uint(i)&1 != 0 {
				e.channels[i].keyOff()
			}
		}
		return
	}
	for i := 0; i < 6; i++ {
		if v>>uint(i)&1 != 0 {
			e.channels[i].keyOn()
		}
	}
}

// clock advances every channel and returns a mask of channels that ended.
func (e *adpcmAEngine) clock() uint8 {
	var ended uint8
	for i := range e.channels {
		if e.channels[i].clock() {
			ended |= 1 << uint(i)
		}
	}
	return ended
}

func (e *adpcmAEngine) output(l, r *int32) {
	for i := range e.channels {
		e.channels[i].output(l, r)
	}
}

// adpcmBChannel is the single variable-rate delta-T channel.
type adpcmBChannel struct {
	c *Chip

	playing    bool
	curAddress uint32
	curNibble  int
	curByte    uint8
	position   uint32
	accum      int32
	prevAccum  int32
	step       int32
	eos        bool
}

func (b *adpcmBChannel) reg(i int) uint8 { return b.c.regs[0][0x10+i] }

func (b *adpcmBChannel) start() uint32 {
	return uint32(b.reg(3))<<8 | uint32(b.reg(4))<<16
}

func (b *adpcmBChannel) end() uint32 {
	return uint32(b.reg(5))<<8 | uint32(b.reg(6))<<16 | 0xff
}

func (b *adpcmBChannel) delta() uint32 {
	return uint32(b.reg(9)) | uint32(b.reg(10))<<8
}

func (b *adpcmBChannel) keyOn() {
	b.playing = true
	b.eos = false
	b.curAddress = b.start()
	b.curNibble = 0
	b.position = 0
	b.accum = 0
	b.prevAccum = 0
	b.step = adpcmBStepMin
}

func (b *adpcmBChannel) keyOff() { b.playing = false }

func (b *adpcmBChannel) romByte(addr uint32) uint8 {
	rom := b.c.ROMB
	if len(rom) == 0 {
		return 0
	}
	return rom[addr%uint32(len(rom))]
}

// clock advances the delta-T channel by one FM sample. The delta register is
// a 16-bit rate; the channel steps one nibble each time it overflows.
func (b *adpcmBChannel) clock() {
	if !b.playing || b.reg(0)&0x80 == 0 {
		return
	}
	pos := uint32(b.position) + b.delta()
	b.position = pos & 0xffff
	if pos < 0x10000 {
		return
	}
	b.decodeNibble()
}

func (b *adpcmBChannel) decodeNibble() {
	var data uint8
	if b.curNibble == 0 {
		if b.curAddress > b.end() {
			if b.reg(0)&0x10 != 0 { // repeat
				b.curAddress = b.start()
			} else {
				b.playing = false
				b.eos = true
				b.accum = 0
				return
			}
		}
		b.curByte = b.romByte(b.curAddress)
		b.curAddress++
		data = b.curByte >> 4
		b.curNibble = 1
	} else {
		data = b.curByte & 0x0f
		b.curNibble = 0
	}

	b.prevAccum = b.accum
	delta := (2*int32(data&7) + 1) * b.step / 8
	if data&8 != 0 {
		delta = -delta
	}
	b.accum += delta
	if b.accum > 32767 {
		b.accum = 32767
	} else if b.accum < -32768 {
		b.accum = -32768
	}

	b.step = b.step * int32(adpcmBStepScale[data&7]) / 64
	if b.step < adpcmBStepMin {
		b.step = adpcmBStepMin
	} else if b.step > adpcmBStepMax {
		b.step = adpcmBStepMax
	}
}

func (b *adpcmBChannel) output(l, r *int32) {
	if !b.playing {
		return
	}
	// Interpolate between the previous and current decoded samples using the
	// fractional position, then apply the linear level.
	pos := int32(b.position)
	value := (b.prevAccum*((pos^0xffff)+1) + b.accum*pos) >> 16
	value = value * int32(b.reg(11)) >> 9

	ctrl := b.reg(1)
	if ctrl&0x80 != 0 {
		*l += value
	}
	if ctrl&0x40 != 0 {
		*r += value
	}
}
