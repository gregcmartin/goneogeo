package frontend

import (
	"io"
	"sync"

	"github.com/gregcmartin/goneogeo/internal/ym2610"
)

// audioSource resamples the chip's native 55.5kHz stereo output to the
// playback rate and hands it to the audio device as little-endian 16-bit
// stereo frames.
type audioSource struct {
	mu   sync.Mutex
	chip *ym2610.Chip

	outRate int
	inRate  int

	// Linear interpolation state.
	pos       int64 // 16.16 fixed point position between prev and next
	step      int64
	prevL     int32
	prevR     int32
	nextL     int32
	nextR     int32
	haveFirst bool

	// staging holds chip samples pulled under the lock.
	staging []int16
	sHead   int
	sLen    int

	// leftover carries a partial output frame between Read calls.
	leftover []byte

	// volume is a 0-256 linear scale applied on the way out.
	volume int32

	// baseStep is the nominal resample ratio. The emulator runs at the
	// display's 60Hz while the hardware ran at 59.185Hz, so the chip
	// produces samples slightly faster than they are consumed. Nudging the
	// step by a fraction of a percent based on how full the queue is
	// absorbs that without dropouts; the pitch shift is far below audible.
	baseStep int64
}

func newAudioSource(chip *ym2610.Chip, outRate int) *audioSource {
	a := &audioSource{
		chip:    chip,
		outRate: outRate,
		inRate:  chip.SampleRate(),
		staging: make([]int16, 16384),
	}
	a.step = int64(a.inRate) * 65536 / int64(outRate)
	a.baseStep = a.step
	a.volume = 256
	return a
}

// SetVolume sets playback level as a percentage, or silences output.
func (a *audioSource) SetVolume(percent int, muted bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if muted || percent <= 0 {
		a.volume = 0
		return
	}
	if percent > 100 {
		percent = 100
	}
	a.volume = int32(percent) * 256 / 100
}

// retune adjusts the resample ratio towards keeping the queue near its
// target depth. Called once per Read, so it reacts over tens of
// milliseconds rather than per sample.
func (a *audioSource) retune() {
	// Aim to keep about 40ms of chip audio queued.
	target := a.inRate * 40 / 1000
	have := a.chip.Available() + (a.sLen-a.sHead)/2
	drift := float64(have-target) / float64(target)
	if drift > 1 {
		drift = 1
	}
	if drift < -1 {
		drift = -1
	}
	// At most a 2% correction either way.
	a.step = a.baseStep + int64(float64(a.baseStep)*0.02*drift)
}

// pull refills the staging buffer from the chip. Called with the lock held.
func (a *audioSource) pull() bool {
	if a.sHead < a.sLen {
		return true
	}
	n := a.chip.ReadSamples(a.staging)
	a.sHead, a.sLen = 0, n
	return n > 0
}

// nextSample advances the interpolation source by one chip frame.
func (a *audioSource) nextSample() bool {
	if !a.pull() {
		return false
	}
	a.prevL, a.prevR = a.nextL, a.nextR
	a.nextL = int32(a.staging[a.sHead])
	a.nextR = int32(a.staging[a.sHead+1])
	a.sHead += 2
	return true
}

// Read implements io.Reader for the audio device. It never blocks: if the
// emulator has not produced enough audio yet, it pads with the last sample
// so playback stays smooth rather than crackling.
func (a *audioSource) Read(buf []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.retune()

	n := 0
	if len(a.leftover) > 0 {
		n = copy(buf, a.leftover)
		a.leftover = a.leftover[n:]
	}

	for n+4 <= len(buf) {
		if !a.haveFirst {
			if !a.nextSample() {
				break
			}
			a.haveFirst = true
		}
		for a.pos >= 65536 {
			a.pos -= 65536
			if !a.nextSample() {
				// Starved: hold the current sample rather than clicking.
				a.pos = 0
				break
			}
		}
		frac := a.pos
		l := a.prevL + (a.nextL-a.prevL)*int32(frac)/65536
		r := a.prevR + (a.nextR-a.prevR)*int32(frac)/65536
		a.pos += a.step

		l = l * a.volume >> 8
		r = r * a.volume >> 8

		buf[n] = byte(l)
		buf[n+1] = byte(l >> 8)
		buf[n+2] = byte(r)
		buf[n+3] = byte(r >> 8)
		n += 4
	}

	// Pad any remainder with silence so the device always gets a full buffer.
	for n < len(buf) {
		buf[n] = 0
		n++
	}
	return n, nil
}

var _ io.Reader = (*audioSource)(nil)
