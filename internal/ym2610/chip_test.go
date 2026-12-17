package ym2610

import (
	"slices"
	"testing"
)

func TestBatchedSSGCounter(t *testing.T) {
	// Include counters above the current period, as when a register
	// write shortens a running tone.
	for period := uint32(1); period <= 64; period++ {
		for initial := uint32(0); initial <= 80; initial++ {
			wantCount, wantEdges := initial, uint32(0)
			for tick := 0; tick < 18; tick++ {
				wantCount++
				if wantCount >= period {
					wantCount = 0
					wantEdges++
				}
			}
			count := initial
			if edges := advanceSSG(&count, period); edges != wantEdges || count != wantCount {
				t.Fatalf("period %d count %d: got (%d,%d), want (%d,%d)", period, initial, edges, count, wantEdges, wantCount)
			}
		}
	}
}

func TestSampleRingWrapAndRestore(t *testing.T) {
	chip := New(8000000, 4000000)
	chip.buf = []int16{5, 6, 7, 8, 0, 0, 1, 2, 3, 4}
	chip.bufHead, chip.bufTail = 6, 4
	st := chip.Snapshot()
	dst := make([]int16, 7)
	if n := chip.ReadSamples(dst); n != 6 || !slices.Equal(dst, []int16{1, 2, 3, 4, 5, 6, 0}) || chip.Available() != 1 {
		t.Fatal("split a stereo frame or lost samples across wrap", n, dst)
	}
	chip.Restore(st)
	dst = make([]int16, 8)
	if n := chip.ReadSamples(dst); n != 8 || !slices.Equal(dst, []int16{1, 2, 3, 4, 5, 6, 7, 8}) || chip.Available() != 0 {
		t.Fatal("pending audio changed after restore", n, dst)
	}
}

func TestQuietThreshold(t *testing.T) {
	for _, v := range waveform {
		if attenuationToVolume(uint32(v&0x7fff)+egQuiet*4) != 0 {
			t.Fatal("quiet optimization would discard audible output")
		}
	}
}
