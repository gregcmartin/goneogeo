package ym2610

// Envelope generator states.
const (
	egAttack = iota
	egDecay
	egSustain
	egRelease
)

// Above this attenuation even the largest 13-bit power-table entry
// shifts down to exactly zero (attenuation is in units of 1/64 octave).
const egQuiet = 13 * 64

// opSlot maps a logical operator (OP1..OP4) to its register slot. The OPN
// register layout interleaves the operators as OP1, OP3, OP2, OP4.
var opSlot = [4]uint32{0, 2, 1, 3}

// operator is one of the four FM operators in a channel.
type operator struct {
	ch  *channel
	idx int // logical operator index 0..3

	phase    uint32
	envAtten uint32
	envState int

	// Cached per-operator values, refreshed whenever registers change.
	phaseStep  uint32
	detune     int32
	multiple   uint32
	totalLevel uint32
	egSustain  uint32
	egRate     [4]uint32
	dynamic    bool // phase step depends on the LFO
	blockFreq  uint32
}

// channel is one FM channel.
type channel struct {
	c  *Chip
	nr int // 0..5 in OPNA numbering; the YM2610 uses 1, 2, 4 and 5

	ops      [4]operator
	feedback [2]int32
	feedIn   int32
}

// fmEngine holds all six OPNA channel slots.
type fmEngine struct {
	c          *Chip
	channels   [6]channel
	envCounter uint32
	lfoCounter uint32
	lfoAM      uint32
	lfoRawPM   int32
}

func (e *fmEngine) init(c *Chip) {
	e.c = c
	for i := range e.channels {
		ch := &e.channels[i]
		ch.c = c
		ch.nr = i
		for j := range ch.ops {
			ch.ops[j].ch = ch
			ch.ops[j].idx = j
			ch.ops[j].envState = egRelease
			ch.ops[j].envAtten = 0x3ff
		}
	}
}

// --- register access ------------------------------------------------------

// bank and channel index within a bank.
func (ch *channel) bank() int   { return ch.nr / 3 }
func (ch *channel) inBank() int { return ch.nr % 3 }

// chReg reads a per-channel register at base.
func (ch *channel) chReg(base uint8) uint8 {
	return ch.c.regs[ch.bank()][int(base)+ch.inBank()]
}

// opReg reads a per-operator register at base for logical operator i.
func (ch *channel) opReg(base uint8, i int) uint8 {
	return ch.c.regs[ch.bank()][uint32(base)+opSlot[i]*4+uint32(ch.inBank())]
}

func (ch *channel) algorithm() uint32 { return uint32(ch.chReg(0xb0) & 7) }
func (ch *channel) feedbackAmt() uint32 {
	return uint32(ch.chReg(0xb0) >> 3 & 7)
}
func (ch *channel) panLeft() bool  { return ch.chReg(0xb4)&0x80 != 0 }
func (ch *channel) panRight() bool { return ch.chReg(0xb4)&0x40 != 0 }
func (ch *channel) amSens() uint32 { return uint32(ch.chReg(0xb4) >> 4 & 3) }
func (ch *channel) pmSens() uint32 { return uint32(ch.chReg(0xb4) & 7) }

func (ch *channel) blockFreq() uint32 {
	return uint32(ch.chReg(0xa4)&0x3f)<<8 | uint32(ch.chReg(0xa0))
}

// --- operator caching -----------------------------------------------------

// effectiveRate applies key scaling to a raw envelope rate.
func effectiveRate(raw, ksr uint32) uint32 {
	if raw == 0 {
		return 0
	}
	r := raw + ksr
	if r > 63 {
		r = 63
	}
	return r
}

// cache recomputes the derived values an operator needs to run.
func (o *operator) cache() {
	ch := o.ch
	i := o.idx

	blockFreq := ch.blockFreq()
	// Channel 2 of bank 0 supports per-operator frequencies in multi mode.
	if ch.nr == 2 && ch.c.regs[0][0x27]&0xc0 != 0 {
		switch i {
		case 0: // OP1 keeps the channel frequency
		case 1:
			blockFreq = ch.c.multiFreq(0)
		case 2:
			blockFreq = ch.c.multiFreq(1)
		case 3:
			blockFreq = ch.c.multiFreq(2)
		}
	}
	o.blockFreq = blockFreq

	// The 5-bit key code is the top four bits of block/fnum plus a mixed bit.
	keycode := blockFreq >> 10 & 0x0f << 1
	keycode |= (0xfe80 >> (blockFreq >> 7 & 0x0f)) & 1

	dt := uint32(ch.opReg(0x30, i) >> 4 & 7)
	o.detune = detuneAdjustment(dt, keycode)

	o.multiple = uint32(ch.opReg(0x30, i)&0x0f) * 2
	if o.multiple == 0 {
		o.multiple = 1
	}

	o.totalLevel = uint32(ch.opReg(0x40, i)&0x7f) << 3

	sl := uint32(ch.opReg(0x80, i) >> 4 & 0x0f)
	sl |= (sl + 1) & 0x10
	o.egSustain = sl << 5

	ksr := uint32(ch.opReg(0x50, i) >> 6 & 3)
	ksrval := keycode >> (ksr ^ 3)
	o.egRate[egAttack] = effectiveRate(uint32(ch.opReg(0x50, i)&0x1f)*2, ksrval)
	o.egRate[egDecay] = effectiveRate(uint32(ch.opReg(0x60, i)&0x1f)*2, ksrval)
	o.egRate[egSustain] = effectiveRate(uint32(ch.opReg(0x70, i)&0x1f)*2, ksrval)
	o.egRate[egRelease] = effectiveRate(uint32(ch.opReg(0x80, i)&0x0f)*4+2, ksrval)

	o.dynamic = ch.c.fm.lfoEnabled() && ch.pmSens() != 0
	if !o.dynamic {
		o.phaseStep = o.computePhaseStep(0)
	}
}

func (o *operator) amEnabled() bool  { return o.ch.opReg(0x60, o.idx)&0x80 != 0 }
func (o *operator) ssgEnabled() bool { return o.ch.opReg(0x90, o.idx)&0x08 != 0 }

// computePhaseStep derives the per-sample phase increment.
func (o *operator) computePhaseStep(rawPM int32) uint32 {
	fnum := (o.blockFreq & 0x7ff) << 1
	if pm := o.ch.pmSens(); pm != 0 {
		fnum = uint32(int32(fnum) + lfoPMPhaseAdjustment(o.blockFreq>>4&0x7f, pm, rawPM))
		fnum &= 0xfff
	}
	block := o.blockFreq >> 11 & 7
	step := (fnum << block) >> 2
	step = uint32(int32(step) + o.detune)
	step &= 0x1ffff
	return (step * o.multiple) >> 1
}

// --- envelope -------------------------------------------------------------

func (o *operator) keyOn() {
	if o.envState == egAttack {
		return
	}
	o.envState = egAttack
	o.phase = 0
	if o.egRate[egAttack] >= 62 {
		o.envAtten = 0
	}
}

func (o *operator) keyOff() {
	if o.envState >= egRelease {
		return
	}
	o.envState = egRelease
}

func (o *operator) clockEnvelope(counter uint32) {
	if o.envState == egAttack && o.envAtten == 0 {
		o.envState = egDecay
	}
	if o.envState == egDecay && o.envAtten >= o.egSustain {
		o.envState = egSustain
	}

	rate := o.egRate[o.envState]
	shift := rate >> 2
	cnt := counter << shift
	if cnt&0x7ff != 0 {
		return
	}
	bitPos := uint32(11)
	if shift > 11 {
		bitPos = shift
	}
	inc := attenuationIncrement(rate, cnt>>bitPos&7)

	if o.envState == egAttack {
		// Rates of 62 and 63 stop incrementing after the initial key on.
		if rate < 62 {
			o.envAtten += (^o.envAtten * inc) >> 4
		}
		return
	}
	if !o.ssgEnabled() {
		o.envAtten += inc
	} else if o.envAtten < 0x200 {
		o.envAtten += 4 * inc
	}
	if o.envAtten >= 0x400 {
		o.envAtten = 0x3ff
	}
}

// envelopeAttenuation is the final attenuation including total level and AM.
func (o *operator) envelopeAttenuation(amOffset uint32) uint32 {
	result := o.envAtten
	if o.amEnabled() {
		result += amOffset
	}
	result += o.totalLevel
	if result > 0x3ff {
		result = 0x3ff
	}
	return result
}

// computeVolume converts a phase into a signed 14-bit sample.
func (o *operator) computeVolume(phase, amOffset uint32) int32 {
	if o.envAtten+o.totalLevel >= egQuiet {
		return 0
	}
	sin := uint32(waveform[phase&0x3ff])
	env := o.envelopeAttenuation(amOffset) << 2
	result := int32(attenuationToVolume((sin & 0x7fff) + env))
	if sin&0x8000 != 0 {
		return -result
	}
	return result
}

func (o *operator) clockPhase(rawPM int32) {
	step := o.phaseStep
	if o.dynamic {
		step = o.computePhaseStep(rawPM)
	}
	o.phase += step
}

func (o *operator) phaseIndex() uint32 { return o.phase >> 10 }

// --- channel output -------------------------------------------------------

// output computes one sample for a channel and adds it to l and r.
func (ch *channel) output(amOffset uint32, l, r *int32) {
	fb := ch.feedbackAmt()
	var opmod int32
	if fb != 0 {
		opmod = (ch.feedback[0] + ch.feedback[1]) >> (10 - fb)
	}
	op1 := ch.ops[0].computeVolume(uint32(int32(ch.ops[0].phaseIndex())+opmod), amOffset)
	ch.feedback[0] = ch.feedback[1]
	ch.feedback[1] = op1

	var result int32
	op := func(i int, mod int32) int32 {
		return ch.ops[i].computeVolume(uint32(int32(ch.ops[i].phaseIndex())+mod), amOffset)
	}

	switch ch.algorithm() {
	case 0: // 1 -> 2 -> 3 -> 4
		v := op(1, op1>>1)
		v = op(2, v>>1)
		result = op(3, v>>1)
	case 1: // (1 + 2) -> 3 -> 4
		v := op1 + op(1, 0)
		v = op(2, v>>1)
		result = op(3, v>>1)
	case 2: // 1 + (2 -> 3) -> 4
		v := op(2, op(1, 0)>>1)
		result = op(3, (op1+v)>>1)
	case 3: // (1 -> 2) + 3 -> 4
		v := op(1, op1>>1) + op(2, 0)
		result = op(3, v>>1)
	case 4: // (1 -> 2) + (3 -> 4)
		result = op(1, op1>>1) + op(3, op(2, 0)>>1)
	case 5: // 1 -> 2, 1 -> 3, 1 -> 4
		m := op1 >> 1
		result = op(1, m) + op(2, m) + op(3, m)
	case 6: // (1 -> 2) + 3 + 4
		result = op(1, op1>>1) + op(2, 0) + op(3, 0)
	default: // all four in parallel
		result = op1 + op(1, 0) + op(2, 0) + op(3, 0)
	}

	result >>= 1
	if ch.panLeft() {
		*l += result
	}
	if ch.panRight() {
		*r += result
	}
}

// --- engine ---------------------------------------------------------------

func (e *fmEngine) lfoEnabled() bool { return e.c.regs[0][0x22]&0x08 != 0 }
func (e *fmEngine) lfoRate() uint32  { return uint32(e.c.regs[0][0x22] & 7) }

// clockLFO advances the low frequency oscillator and returns the raw PM value.
func (e *fmEngine) clockLFO() int32 {
	if !e.lfoEnabled() {
		e.lfoCounter = 0
		e.lfoAM = 0
		return 0
	}
	sub := e.lfoCounter & 0xff
	e.lfoCounter++
	if sub >= uint32(lfoMaxCount[e.lfoRate()]) {
		e.lfoCounter += sub ^ 0xff
	}

	e.lfoAM = e.lfoCounter >> 8 & 0x3f
	if e.lfoCounter>>14&1 == 0 {
		e.lfoAM ^= 0x3f
	}

	pm := int32(e.lfoCounter >> 10 & 7)
	if e.lfoCounter>>13&1 != 0 {
		pm ^= 7
	}
	if e.lfoCounter>>14&1 != 0 {
		return -pm
	}
	return pm
}

// amOffset is the AM contribution for a channel's sensitivity setting.
func (e *fmEngine) amOffset(ch *channel) uint32 {
	shift := uint32(1<<(ch.amSens()^3)) - 1
	return (e.lfoAM << 1) >> shift
}

// clock advances the FM engine one sample and returns the envelope counter.
func (e *fmEngine) clock() uint32 {
	rawPM := e.clockLFO()
	e.lfoRawPM = rawPM

	// The envelope subcounter counts 0,1,2 then skips 3.
	e.envCounter++
	if e.envCounter&3 == 3 {
		e.envCounter++
	}
	envTick := e.envCounter >> 2

	for i := range e.channels {
		if !ym2610ChannelActive(i) {
			continue
		}
		ch := &e.channels[i]
		for j := range ch.ops {
			o := &ch.ops[j]
			if e.envCounter&3 == 0 {
				o.clockEnvelope(envTick)
			}
			o.clockPhase(rawPM)
		}
	}
	return e.envCounter
}

// output mixes every active channel.
func (e *fmEngine) output(l, r *int32) {
	for i := range e.channels {
		if !ym2610ChannelActive(i) {
			continue
		}
		ch := &e.channels[i]
		ch.output(e.amOffset(ch), l, r)
	}
}

// ym2610ChannelActive reports whether an OPNA channel slot exists on the
// YM2610, which only fits four of the six.
func ym2610ChannelActive(i int) bool { return i != 0 && i != 3 }

// recache refreshes every operator after a register change.
func (e *fmEngine) recache() {
	for i := range e.channels {
		ch := &e.channels[i]
		for j := range ch.ops {
			ch.ops[j].cache()
		}
	}
}
