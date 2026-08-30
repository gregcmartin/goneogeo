package neogeo

import "time"

// RTC models the uPD4990A calendar chip on the MVS board. The BIOS will not
// finish booting until it sees the time-pulse output toggling, and it reads
// the date through the chip's serial interface.
//
// The chip is wired in serial mode with CS and OE tied high.
type RTC struct {
	shift   [6]uint8 // 48 bit data shift register
	cmdReg  uint8    // 4 bit serial command register
	counter [6]uint8 // second, minute, hour, day, month|weekday, year (BCD)
	cmd     uint8

	dataIn, clk, stb bool
	tp, dataOut      bool

	tpAccum    int64
	tpHalf     int64 // 68000 cycles per TP transition
	outAccum   int64
	outHalf    int64
	secAccum   int64
	holdOutput bool // data out is a periodic pulse rather than the shift LSB

	// OnEvent, when set, observes the serial exchange. Debug only.
	OnEvent func(kind string, v uint8)
}

// uPD4990A command codes.
const (
	rtcRegisterHold = 0x0
	rtcShift        = 0x1
	rtcTimeSet      = 0x2
	rtcTimeRead     = 0x3
	rtcTP64Hz       = 0x4
	rtcTP256Hz      = 0x5
	rtcTP2048Hz     = 0x6
	rtcTP4096Hz     = 0x7
	rtcTP1sInt      = 0x8
	rtcTP10sInt     = 0x9
	rtcTP30sInt     = 0xa
	rtcTP60sInt     = 0xb
)

func bcd(v int) uint8 { return uint8(v/10<<4 | v%10) }

// NewRTC seeds the calendar from the host clock.
func NewRTC() *RTC {
	r := &RTC{}
	now := time.Now()
	r.counter[0] = bcd(now.Second())
	r.counter[1] = bcd(now.Minute())
	r.counter[2] = bcd(now.Hour())
	r.counter[3] = bcd(now.Day())
	r.counter[4] = bcd(int(now.Month())) | uint8(now.Weekday())<<4
	r.counter[5] = bcd(now.Year() % 100)
	r.setTPRate(64)
	r.holdOutput = true
	r.outHalf = CPUClock / 2 // 1Hz pulse
	return r
}

// setTPRate programs the time pulse in Hz.
func (r *RTC) setTPRate(hz int64) {
	if hz <= 0 {
		hz = 64
	}
	r.setTPHalf(CPUClock / (hz * 2))
}

// setTPInterval programs the time pulse as a pulse every n seconds. The BIOS
// times these against its own frame counter to prove the clock is alive, so
// the rate has to be right.
func (r *RTC) setTPInterval(seconds int64) {
	r.setTPHalf(CPUClock * seconds / 2)
}

func (r *RTC) setTPHalf(half int64) {
	if half < 1 {
		half = 1
	}
	r.tpHalf = half
	r.tpAccum = 0
}

// Run advances the chip by a number of 68000 cycles.
func (r *RTC) Run(cycles int64) {
	r.tpAccum += cycles
	for r.tpAccum >= r.tpHalf {
		r.tpAccum -= r.tpHalf
		r.tp = !r.tp
	}
	if r.holdOutput && r.outHalf > 0 {
		r.outAccum += cycles
		for r.outAccum >= r.outHalf {
			r.outAccum -= r.outHalf
			r.dataOut = !r.dataOut
		}
	}
	r.secAccum += cycles
	for r.secAccum >= CPUClock {
		r.secAccum -= CPUClock
		r.tickSecond()
	}
}

// tickSecond advances the BCD calendar by one second.
func (r *RTC) tickSecond() {
	inc := func(i int, limit uint8) bool {
		v := r.counter[i]
		lo, hi := v&0x0f, v>>4
		lo++
		if lo > 9 {
			lo = 0
			hi++
		}
		v = hi<<4 | lo
		if v >= limit {
			r.counter[i] = 0
			return true
		}
		r.counter[i] = v
		return false
	}
	if !inc(0, 0x60) {
		return
	}
	if !inc(1, 0x60) {
		return
	}
	if !inc(2, 0x24) {
		return
	}
	// Day rollover is close enough for a clock nothing depends on.
	r.counter[3]++
}

// TP reports the time pulse output.
func (r *RTC) TP() bool { return r.tp }

// DataOut reports the serial data output.
func (r *RTC) DataOut() bool { return r.dataOut }

// Control accepts a write to the calendar control port: bit 0 is DATA IN,
// bit 1 is CLK and bit 2 is STB.
func (r *RTC) Control(v uint8) {
	din := v&0x01 != 0
	clk := v&0x02 != 0
	stb := v&0x04 != 0

	r.dataIn = din

	if clk && !r.clk { // rising edge
		if r.OnEvent != nil {
			var b uint8
			if din {
				b |= 1
			}
			if r.dataOut {
				b |= 2
			}
			r.OnEvent("clk", b)
		}
		// The 4 bit command register always shifts.
		in := r.cmdReg & 1
		r.cmdReg >>= 1
		if din {
			r.cmdReg |= 1 << 3
		}

		if r.cmd == rtcShift {
			for i := 0; i < 6; i++ {
				r.shift[i] >>= 1
				if i == 5 {
					r.shift[i] |= in << 7
				} else if r.shift[i+1]&1 != 0 {
					r.shift[i] |= 0x80
				}
			}
			r.dataOut = r.shift[0]&1 != 0
		}
	}
	r.clk = clk

	if stb && !r.stb { // rising edge latches the command
		r.cmd = r.cmdReg & 0x0f
		if r.OnEvent != nil {
			r.OnEvent("cmd", r.cmd)
		}
		r.applyCommand()
	}
	r.stb = stb
}

func (r *RTC) applyCommand() {
	switch r.cmd {
	case rtcRegisterHold:
		r.setTPRate(64)
		r.holdOutput = true
		r.outHalf = CPUClock / 2
	case rtcShift:
		r.holdOutput = false
		r.dataOut = r.shift[0]&1 != 0
	case rtcTimeSet:
		copy(r.counter[:], r.shift[:])
	case rtcTimeRead:
		copy(r.shift[:], r.counter[:])
		r.holdOutput = true
		r.outHalf = CPUClock / 2
	case rtcTP64Hz:
		r.setTPRate(64)
	case rtcTP256Hz:
		r.setTPRate(256)
	case rtcTP2048Hz:
		r.setTPRate(2048)
	case rtcTP4096Hz:
		r.setTPRate(4096)
	case rtcTP1sInt:
		r.setTPInterval(1)
	case rtcTP10sInt:
		r.setTPInterval(10)
	case rtcTP30sInt:
		r.setTPInterval(30)
	case rtcTP60sInt:
		r.setTPInterval(60)
	}
}
