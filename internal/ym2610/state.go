package ym2610

// OperatorState is one FM operator's live state. The cached register-derived
// values are left out: they are rebuilt from the registers on restore.
type OperatorState struct {
	Phase    uint32
	EnvAtten uint32
	EnvState int
}

// ChannelState is one FM channel.
type ChannelState struct {
	Ops      [4]OperatorState
	Feedback [2]int32
	FeedIn   int32
}

// ADPCMAState is one of the six sample channels.
type ADPCMAState struct {
	Playing     bool
	CurAddress  uint32
	CurNibble   int
	CurByte     uint8
	Accumulator int32
	StepIndex   int
}

// ADPCMBState is the delta-T channel.
type ADPCMBState struct {
	Playing    bool
	CurAddress uint32
	CurNibble  int
	CurByte    uint8
	Position   uint32
	Accum      int32
	PrevAccum  int32
	Step       int32
	EOS        bool
}

// SSGState is the square wave section.
type SSGState struct {
	ToneCount  [3]uint32
	ToneState  [3]uint32
	NoiseCount uint32
	NoiseShift uint32
	NoiseState uint32
	EnvCount   uint32
	EnvStep    uint32
	EnvHold    bool
	EnvAlt     bool
	EnvAtt     bool
	EnvHolt    bool
}

// State is a serialisable snapshot of the whole chip, including any samples
// still queued for the host. Those have to travel with the state or a restore
// produces a slightly different audio stream than the run it came from.
type State struct {
	Regs     [2][256]uint8
	Addr     [2]uint8
	Channels [6]ChannelState

	EnvCounter uint32
	LFOCounter uint32
	LFOAM      uint32
	LFORawPM   int32

	SSG    SSGState
	ADPCMA [6]ADPCMAState
	ADPCMB ADPCMBState

	EOS    uint8
	Status uint8

	TimerA, TimerB           int32
	TimerACount, TimerBCount int32
	IRQ                      bool
	CycleAccum               int64

	// Pending holds the samples generated but not yet collected.
	Pending []int16
}

// Snapshot captures the chip.
func (c *Chip) Snapshot() State {
	var s State
	s.Regs = c.regs
	s.Addr = c.addr
	for i := range c.fm.channels {
		ch := &c.fm.channels[i]
		s.Channels[i].Feedback = ch.feedback
		s.Channels[i].FeedIn = ch.feedIn
		for j := range ch.ops {
			o := &ch.ops[j]
			s.Channels[i].Ops[j] = OperatorState{
				Phase: o.phase, EnvAtten: o.envAtten, EnvState: o.envState,
			}
		}
	}
	s.EnvCounter = c.fm.envCounter
	s.LFOCounter = c.fm.lfoCounter
	s.LFOAM = c.fm.lfoAM
	s.LFORawPM = c.fm.lfoRawPM

	s.SSG = SSGState{
		ToneCount: c.ssg.toneCount, ToneState: c.ssg.toneState,
		NoiseCount: c.ssg.noiseCount, NoiseShift: c.ssg.noiseShift,
		NoiseState: c.ssg.noiseState, EnvCount: c.ssg.envCount,
		EnvStep: c.ssg.envStep, EnvHold: c.ssg.envHold,
		EnvAlt: c.ssg.envAlt, EnvAtt: c.ssg.envAtt, EnvHolt: c.ssg.envHolt,
	}
	for i := range c.apa.channels {
		a := &c.apa.channels[i]
		s.ADPCMA[i] = ADPCMAState{
			Playing: a.playing, CurAddress: a.curAddress, CurNibble: a.curNibble,
			CurByte: a.curByte, Accumulator: a.accumulator, StepIndex: a.stepIndex,
		}
	}
	b := &c.apb
	s.ADPCMB = ADPCMBState{
		Playing: b.playing, CurAddress: b.curAddress, CurNibble: b.curNibble,
		CurByte: b.curByte, Position: b.position, Accum: b.accum,
		PrevAccum: b.prevAccum, Step: b.step, EOS: b.eos,
	}
	s.EOS, s.Status = c.eos, c.stat
	s.TimerA, s.TimerB = c.timerA, c.timerB
	s.TimerACount, s.TimerBCount = c.timerACount, c.timerBCount
	s.IRQ, s.CycleAccum = c.irq, c.cycleAccum

	s.Pending = make([]int16, 0, c.Available()*2)
	for h := c.bufHead; h != c.bufTail; h = (h + 2) % len(c.buf) {
		s.Pending = append(s.Pending, c.buf[h], c.buf[h+1])
	}
	return s
}

// ValidState checks counters and table indices used during synthesis.
func (c *Chip) ValidState(s *State) bool {
	if len(s.Pending)%2 != 0 || len(s.Pending) >= len(c.buf) || s.CycleAccum < 0 || s.CycleAccum >= int64(c.z80Clock) {
		return false
	}
	for i := range s.Channels {
		for _, op := range s.Channels[i].Ops {
			if op.EnvState < egAttack || op.EnvState > egRelease {
				return false
			}
		}
		if uint(s.ADPCMA[i].StepIndex) >= uint(len(adpcmASteps)) {
			return false
		}
	}
	return true
}

// Restore puts the chip back into a snapshotted state and rebuilds every
// value that is derived from the registers.
func (c *Chip) Restore(s State) {
	c.regs = s.Regs
	c.addr = s.Addr
	for i := range c.fm.channels {
		ch := &c.fm.channels[i]
		ch.feedback = s.Channels[i].Feedback
		ch.feedIn = s.Channels[i].FeedIn
		for j := range ch.ops {
			o := &ch.ops[j]
			o.phase = s.Channels[i].Ops[j].Phase
			o.envAtten = s.Channels[i].Ops[j].EnvAtten
			o.envState = s.Channels[i].Ops[j].EnvState
		}
	}
	c.fm.envCounter = s.EnvCounter
	c.fm.lfoCounter = s.LFOCounter
	c.fm.lfoAM = s.LFOAM
	c.fm.lfoRawPM = s.LFORawPM

	c.ssg.toneCount, c.ssg.toneState = s.SSG.ToneCount, s.SSG.ToneState
	c.ssg.noiseCount, c.ssg.noiseShift = s.SSG.NoiseCount, s.SSG.NoiseShift
	c.ssg.noiseState, c.ssg.envCount = s.SSG.NoiseState, s.SSG.EnvCount
	c.ssg.envStep, c.ssg.envHold = s.SSG.EnvStep, s.SSG.EnvHold
	c.ssg.envAlt, c.ssg.envAtt, c.ssg.envHolt = s.SSG.EnvAlt, s.SSG.EnvAtt, s.SSG.EnvHolt

	for i := range c.apa.channels {
		a := &c.apa.channels[i]
		a.playing, a.curAddress = s.ADPCMA[i].Playing, s.ADPCMA[i].CurAddress
		a.curNibble, a.curByte = s.ADPCMA[i].CurNibble, s.ADPCMA[i].CurByte
		a.accumulator, a.stepIndex = s.ADPCMA[i].Accumulator, s.ADPCMA[i].StepIndex
	}
	b := &c.apb
	b.playing, b.curAddress = s.ADPCMB.Playing, s.ADPCMB.CurAddress
	b.curNibble, b.curByte = s.ADPCMB.CurNibble, s.ADPCMB.CurByte
	b.position, b.accum = s.ADPCMB.Position, s.ADPCMB.Accum
	b.prevAccum, b.step, b.eos = s.ADPCMB.PrevAccum, s.ADPCMB.Step, s.ADPCMB.EOS

	c.eos, c.stat = s.EOS, s.Status
	c.timerA, c.timerB = s.TimerA, s.TimerB
	c.timerACount, c.timerBCount = s.TimerACount, s.TimerBCount
	c.irq, c.cycleAccum = s.IRQ, s.CycleAccum

	// Requeue the samples that were outstanding, then rebuild every value
	// derived from the registers.
	c.bufHead, c.bufTail = 0, copy(c.buf, s.Pending)
	c.fm.recache()
}
