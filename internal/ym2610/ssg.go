package ym2610

// ssgEngine is the AY-3-8910 compatible section: three square wave channels
// with a shared noise generator and envelope.
type ssgEngine struct {
	c *Chip

	toneCount [3]uint32
	toneState [3]uint32

	noiseCount uint32
	noiseShift uint32
	noiseState uint32

	envCount uint32
	envStep  uint32
	envHold  bool
	envAlt   bool
	envAtt   bool
	envHolt  bool
}

// ssgVolume maps a 4-bit level to a linear amplitude, 3dB per step.
var ssgVolume = [16]int32{
	0, 40, 60, 86, 124, 186, 269, 425,
	598, 1012, 1400, 2112, 2761, 4013, 5514, 7684,
}

func (s *ssgEngine) init(c *Chip) {
	s.c = c
	s.noiseShift = 1
}

func (s *ssgEngine) reg(i int) uint8 { return s.c.regs[0][i] }

func (s *ssgEngine) tonePeriod(ch int) uint32 {
	p := uint32(s.reg(ch*2)) | uint32(s.reg(ch*2+1)&0x0f)<<8
	if p == 0 {
		p = 1
	}
	return p
}

func (s *ssgEngine) noisePeriod() uint32 {
	p := uint32(s.reg(6) & 0x1f)
	if p == 0 {
		p = 1
	}
	return p
}

func (s *ssgEngine) envPeriod() uint32 {
	p := uint32(s.reg(11)) | uint32(s.reg(12))<<8
	if p == 0 {
		p = 1
	}
	return p
}

// writeEnvShape restarts the envelope generator.
func (s *ssgEngine) writeEnvShape(v uint8) {
	s.envCount = 0
	s.envStep = 0
	cont := v&0x08 != 0
	s.envAtt = v&0x04 != 0
	s.envAlt = v&0x02 != 0
	s.envHolt = v&0x01 != 0
	if !cont {
		// Non-continuous shapes decay once then hold at silence.
		s.envAlt = s.envAtt
		s.envHolt = true
	}
	s.envHold = false
}

// envLevel is the current 4-bit envelope output.
func (s *ssgEngine) envLevel() uint32 {
	step := s.envStep
	if s.envAtt {
		return step
	}
	return 15 - step
}

// advanceSSG counts transitions in one FM sample (18 SSG ticks). A
// register write can shorten the period below the current counter. In
// that case the first tick resets it, just as on a single-tick clock.
func advanceSSG(count *uint32, period uint32) uint32 {
	total := min(*count, period-1) + 18
	*count = total % period
	return total / period
}

func (s *ssgEngine) run() {
	for ch := range s.toneCount {
		s.toneState[ch] ^= advanceSSG(&s.toneCount[ch], s.tonePeriod(ch)) & 1
	}
	for n := advanceSSG(&s.noiseCount, s.noisePeriod()); n > 0; n-- {
		// 17-bit LFSR with taps at bits 0 and 3.
		bit := (s.noiseShift ^ (s.noiseShift >> 3)) & 1
		s.noiseShift = s.noiseShift>>1 | bit<<16
		s.noiseState = s.noiseShift & 1
	}

	if s.envHold {
		return
	}
	for n := advanceSSG(&s.envCount, s.envPeriod()); n > 0; n-- {
		s.envStep++
		if s.envStep <= 15 {
			continue
		}
		if s.envAlt {
			s.envAtt = !s.envAtt
		}
		if s.envHolt {
			s.envStep = 15
			s.envHold = true
			s.envCount = 0
			break
		}
		s.envStep = 0
	}
}

// output mixes the three channels into a mono sample.
func (s *ssgEngine) output() int32 {
	mixer := s.reg(7)
	var sum int32
	for ch := 0; ch < 3; ch++ {
		toneOn := mixer>>uint(ch)&1 == 0
		noiseOn := mixer>>uint(ch+3)&1 == 0

		out := uint32(1)
		if toneOn {
			out &= s.toneState[ch]
		}
		if noiseOn {
			out &= s.noiseState
		}
		if out == 0 {
			continue
		}

		vol := uint32(s.reg(8+ch) & 0x0f)
		if s.reg(8+ch)&0x10 != 0 {
			vol = s.envLevel()
		}
		sum += ssgVolume[vol&0x0f]
	}
	return sum
}
