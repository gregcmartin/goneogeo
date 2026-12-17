package frontend

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/ym2610"
)

func TestStereoInterpolationAndPartialReads(t *testing.T) {
	a := newAudioSource(55555, audioSampleRate)
	a.samples = append(a.samples, -32768, 32767, 32767, -32768)
	a.pos = 49152 // 3/4 of a frame, exceeding int32 during multiplication
	out := make([]byte, 8)
	for _, chunk := range [][]byte{out[:1], out[1:3], out[3:]} {
		if n, err := a.Read(chunk); err != nil || n != len(chunk) {
			t.Fatal(n, err)
		}
	}
	if l, r := int16(binary.LittleEndian.Uint16(out)), int16(binary.LittleEndian.Uint16(out[2:])); l != 16383 || r != -16384 {
		t.Fatalf("interpolation overflow or split frame: %d %d", l, r)
	}
	if !bytes.Equal(out[4:], make([]byte, 4)) {
		t.Fatal("expected silence on underrun")
	}
}

func TestAudioDeliveryDuringRestore(t *testing.T) {
	c := ym2610.New(8000000, 4000000)
	a := newAudioSource(c.SampleRate(), audioSampleRate)
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 1003)
		for i := 0; i < 500; i++ {
			a.Read(buf)
		}
	}()
	for i := 0; i < 60; i++ {
		c.Run(67584)
		a.enqueue(c)
		if i%5 == 0 {
			c.Restore(c.Snapshot())
			a.reset()
		}
	}
	<-done
	if c.Available() != 0 {
		t.Fatal("chip ring not drained")
	}
	a.reset()
	buf := bytes.Repeat([]byte{255}, 128)
	a.Read(buf)
	if !bytes.Equal(buf, make([]byte, len(buf))) {
		t.Fatal("stale audio after reset")
	}
}
