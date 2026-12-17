package ym2610

// Status register bits.
const (
	StatusTimerA = 0x01
	StatusTimerB = 0x02
	StatusBusy   = 0x80
)

// Chip is a YM2610.
type Chip struct {
	// ROMA and ROMB are the ADPCM-A and ADPCM-B sample ROMs.
	ROMA []byte
	ROMB []byte

	regs [2][256]uint8
	addr [2]uint8

	fm   fmEngine
	ssg  ssgEngine
	apa  adpcmAEngine
	apb  adpcmBChannel
	eos  uint8 // ADPCM-A end-of-sample flags, read through port 6
	stat uint8

	timerA      int32
	timerB      int32
	timerACount int32
	timerBCount int32

	irq bool

	// Master clock in Hz and the derived FM sample rate.
	Clock      int
	sampleRate int

	// Ring of generated stereo samples awaiting collection.
	buf     []int16
	bufHead int
	bufTail int

	// cycleAccum tracks Z80 cycles owed to the chip.
	cycleAccum int64
	z80Clock   int
}

// New creates a YM2610 running at clock Hz, driven from a Z80 at z80Clock Hz.
func New(clock, z80Clock int) *Chip {
	c := &Chip{
		Clock:      clock,
		z80Clock:   z80Clock,
		sampleRate: clock / 144,
		buf:        make([]int16, 1<<16),
	}
	c.fm.init(c)
	c.ssg.init(c)
	c.apa.init(c)
	c.apb.c = c
	c.Reset()
	return c
}

// SampleRate is the chip's native output rate.
func (c *Chip) SampleRate() int { return c.sampleRate }

// Reset returns the chip to its power-on state.
func (c *Chip) Reset() {
	for b := range c.regs {
		for i := range c.regs[b] {
			c.regs[b][i] = 0
		}
	}
	// SSG channels start muted.
	c.regs[0][0x07] = 0x3f
	c.stat = 0
	c.eos = 0
	c.irq = false
	c.fm.init(c)
	c.fm.recache()
	c.bufHead, c.bufTail = 0, 0
}

// multiFreq returns one of the three channel 2 multi-frequency registers.
func (c *Chip) multiFreq(i int) uint32 {
	return uint32(c.regs[0][0xac+i]&0x3f)<<8 | uint32(c.regs[0][0xa8+i])
}

// --- host interface -------------------------------------------------------

// Read handles a read from one of the chip's four ports.
func (c *Chip) Read(port uint8) uint8 {
	switch port & 3 {
	case 0:
		return c.stat
	case 1:
		// SSG register read back.
		if c.addr[0] < 0x10 {
			return c.regs[0][c.addr[0]]
		}
		return 0
	case 2:
		return c.eos
	}
	return 0
}

// Write handles a write to one of the chip's four ports.
func (c *Chip) Write(port uint8, v uint8) {
	switch port & 3 {
	case 0:
		c.addr[0] = v
	case 1:
		c.writeReg(0, c.addr[0], v)
	case 2:
		c.addr[1] = v
	case 3:
		c.writeReg(1, c.addr[1], v)
	}
}

func (c *Chip) writeReg(bank int, reg uint8, v uint8) {
	c.regs[bank][reg] = v

	if bank == 0 {
		switch {
		case reg < 0x10: // SSG
			if reg == 0x0d {
				c.ssg.writeEnvShape(v)
			}
			return
		case reg < 0x1c: // ADPCM-B
			if reg == 0x10 {
				if v&0x80 != 0 {
					c.apb.keyOn()
				} else {
					c.apb.keyOff()
				}
				if v&0x01 != 0 {
					c.apb.keyOff()
				}
			}
			return
		case reg == 0x22: // LFO
			c.fm.recache()
			return
		case reg == 0x24:
			c.timerA = c.timerA&3 | int32(v)<<2
			return
		case reg == 0x25:
			c.timerA = c.timerA&^3 | int32(v&3)
			return
		case reg == 0x26:
			c.timerB = int32(v)
			return
		case reg == 0x27:
			c.writeTimerControl(v)
			return
		case reg == 0x28:
			c.keyOnOff(v)
			return
		}
	} else if reg < 0x30 {
		// ADPCM-A block lives at the bottom of bank 1.
		c.apa.write(reg, v)
		return
	}

	// Everything else is an FM parameter; refresh the affected operators.
	c.fm.recache()
}

// writeTimerControl handles register $27: timer load, enable and reset.
func (c *Chip) writeTimerControl(v uint8) {
	if v&0x01 != 0 {
		if c.timerACount <= 0 {
			c.timerACount = (1024 - c.timerA) * 1
		}
	} else {
		c.timerACount = 0
	}
	if v&0x02 != 0 {
		if c.timerBCount <= 0 {
			c.timerBCount = (256 - c.timerB) * 16
		}
	} else {
		c.timerBCount = 0
	}
	if v&0x10 != 0 {
		c.stat &^= StatusTimerA
	}
	if v&0x20 != 0 {
		c.stat &^= StatusTimerB
	}
	c.updateIRQ()
	c.fm.recache()
}

// keyOnOff handles register $28.
func (c *Chip) keyOnOff(v uint8) {
	ch := int(v & 3)
	if ch == 3 {
		return
	}
	if v&4 != 0 {
		ch += 3
	}
	channel := &c.fm.channels[ch]
	for i := 0; i < 4; i++ {
		// The operator enable bits are in register order, not logical order.
		if v>>uint(4+opSlot[i])&1 != 0 {
			channel.ops[i].keyOn()
		} else {
			channel.ops[i].keyOff()
		}
	}
}

func (c *Chip) updateIRQ() {
	mask := uint8(0)
	if c.regs[0][0x27]&0x04 != 0 {
		mask |= StatusTimerA
	}
	if c.regs[0][0x27]&0x08 != 0 {
		mask |= StatusTimerB
	}
	c.irq = c.stat&mask != 0
}

// IRQ reports the chip's interrupt line.
func (c *Chip) IRQ() bool { return c.irq }

// --- generation -----------------------------------------------------------

// clockTimers advances the two timers by one FM sample.
func (c *Chip) clockTimers() {
	ctl := c.regs[0][0x27]
	if ctl&0x01 != 0 {
		c.timerACount--
		if c.timerACount <= 0 {
			c.timerACount = 1024 - c.timerA
			c.stat |= StatusTimerA
			c.updateIRQ()
		}
	}
	if ctl&0x02 != 0 {
		c.timerBCount--
		if c.timerBCount <= 0 {
			c.timerBCount = (256 - c.timerB) * 16
			c.stat |= StatusTimerB
			c.updateIRQ()
		}
	}
}

// generateSample produces one stereo frame at the chip's native rate.
func (c *Chip) generateSample() (int16, int16) {
	envCounter := c.fm.clock()

	// ADPCM-A runs at a third of the FM rate.
	if envCounter&3 == 0 {
		c.eos |= c.apa.clock()
	}
	c.apb.clock()
	c.ssg.run()
	c.clockTimers()

	var l, r int32
	c.fm.output(&l, &r)
	c.apa.output(&l, &r)
	c.apb.output(&l, &r)

	// The SSG is mono and sums into both sides.
	s := c.ssg.output()
	l += s
	r += s

	return clamp16(l), clamp16(r)
}

func clamp16(v int32) int16 {
	if v > 32767 {
		return 32767
	}
	if v < -32768 {
		return -32768
	}
	return int16(v)
}

// Run advances the chip by a number of Z80 cycles, filling the sample ring.
func (c *Chip) Run(z80Cycles int64) {
	// Samples owed = cycles * sampleRate / z80Clock.
	c.cycleAccum += z80Cycles * int64(c.sampleRate)
	for c.cycleAccum >= int64(c.z80Clock) {
		c.cycleAccum -= int64(c.z80Clock)
		l, r := c.generateSample()
		next := (c.bufTail + 2) % len(c.buf)
		if next == c.bufHead {
			// Ring full: drop the oldest frame rather than stalling.
			c.bufHead = (c.bufHead + 2) % len(c.buf)
		}
		c.buf[c.bufTail] = l
		c.buf[c.bufTail+1] = r
		c.bufTail = next
	}
}

// Available reports how many stereo frames are buffered.
func (c *Chip) Available() int {
	d := c.bufTail - c.bufHead
	if d < 0 {
		d += len(c.buf)
	}
	return d / 2
}

// ReadSamples copies up to len(dst)/2 stereo frames out of the ring and
// returns the number of int16 values written.
func (c *Chip) ReadSamples(dst []int16) int {
	n := min(len(dst)&^1, c.Available()*2)
	first := copy(dst[:n], c.buf[c.bufHead:])
	copy(dst[first:n], c.buf)
	c.bufHead = (c.bufHead + n) % len(c.buf)
	return n
}

// DiscardSamples drops host audio without altering synthesis or timing.
func (c *Chip) DiscardSamples() { c.bufHead = c.bufTail }
