package session

import (
	"encoding/binary"
	"sync"

	"github.com/gregcmartin/goneogeo/internal/ym2610"
)

const AudioRate = 48000

// Only the emulation thread touches the chip (including its sample ring).
// The audio callback consumes an independent, bounded stereo queue.
type AudioSource struct {
	mu       sync.Mutex
	samples  []int16
	head     int
	target   int
	baseStep int64
	pos      int64 // 16.16 position within the first pair of stereo frames
	volume   int32 // linear gain in units of 1/256

	// Device reads need not end on a stereo frame boundary.
	partial   [4]byte
	remaining int
}

func NewAudioSource(inRate, outRate int) *AudioSource {
	return &AudioSource{
		samples:  make([]int16, 0, inRate/5&^1), // at most 100 ms
		target:   inRate * 40 / 1000,
		baseStep: int64(inRate) * 65536 / int64(outRate),
		volume:   256,
	}
}

func (a *AudioSource) SetVolume(percent int, muted bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.volume = int32(min(100, max(0, percent))) * 256 / 100
	if muted {
		a.volume = 0
	}
}

// Reset discards samples and interpolation history across jumps in time.
func (a *AudioSource) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.samples = a.samples[:0]
	a.head, a.pos = 0, 0
	// Finish any outstanding partial stereo frame with silence.
	clear(a.partial[:])
}

// Enqueue is called once per emulated frame, outside the device callback.
func (a *AudioSource) Enqueue(chip *ym2610.Chip) {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := chip.Available() * 2
	if n > cap(a.samples) {
		chip.DiscardSamples()
		a.samples = a.samples[:0]
		a.head, a.pos = 0, 0
		return
	}
	if len(a.samples)+n > cap(a.samples) {
		// Compact on wrap. If playback stalled, drop the oldest frames.
		a.head = max(a.head, len(a.samples)+n-cap(a.samples))
		a.samples = a.samples[:copy(a.samples, a.samples[a.head:])]
		a.head = 0
	}
	end := len(a.samples)
	a.samples = a.samples[:end+n]
	chip.ReadSamples(a.samples[end:])
}

// Read resamples to little-endian signed 16-bit stereo. Correct drift
// between 60 Hz presentation and 59.185 Hz hardware by at most 2%.
func (a *AudioSource) Read(buf []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	size := len(buf)
	if a.remaining > 0 {
		n := copy(buf, a.partial[4-a.remaining:])
		a.remaining -= n
		buf = buf[n:]
	}
	have := (len(a.samples) - a.head) / 2
	drift := min(a.target, max(-a.target, have-a.target))
	step := a.baseStep + a.baseStep*int64(drift)/(50*int64(a.target))
	for len(buf) > 0 {
		if a.head+4 > len(a.samples) {
			// Never repeat the last waveform during pause or starvation.
			clear(buf)
			a.remaining = (-len(buf)) & 3
			clear(a.partial[:])
			break
		}
		s := a.samples[a.head : a.head+4]
		dst := buf
		if len(dst) < 4 {
			dst = a.partial[:]
		}
		for i := 0; i < 2; i++ {
			// The difference between two int16 samples may need 17 bits.
			v := int64(s[i]) + (int64(s[i+2])-int64(s[i]))*a.pos/65536
			binary.LittleEndian.PutUint16(dst[2*i:], uint16(v*int64(a.volume)>>8))
		}
		a.pos += step
		a.head += int(a.pos>>16) * 2
		a.pos &= 65535
		if len(buf) < 4 {
			a.remaining = 4 - copy(buf, dst)
			break
		}
		buf = buf[4:]
	}
	return size, nil
}
