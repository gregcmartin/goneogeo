package neogeo

import (
	"runtime"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

// TestSoak runs a long session and reports memory behaviour, to catch leaks
// and instability that a short run would miss.
func TestSoak(t *testing.T) {
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	set, _ := romset.Open(*cartFlag)
	bios, err := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
	if err != nil && len(bios.Main) == 0 {
		t.Fatal(err)
	}
	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}

	var m0, m1 runtime.MemStats
	buf := make([]int16, 4096)
	for f := 0; f < 600; f++ {
		sys.RunFrame()
		for sys.YM.ReadSamples(buf) > 0 {
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&m0)
	base := m0.HeapAlloc

	// Drive inputs so game logic keeps changing state.
	for f := 0; f < *framesArg; f++ {
		if f%97 == 0 {
			sys.P1 ^= InA
		}
		if f%211 == 0 {
			sys.StartSel ^= StartP1
		}
		sys.RunFrame()
		for sys.YM.ReadSamples(buf) > 0 {
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&m1)

	mins := float64(*framesArg) / 59.185 / 60
	t.Logf("ran %d frames (%.1f minutes of emulated play)", *framesArg, mins)
	t.Logf("heap after warmup: %.1f MB", float64(base)/1e6)
	t.Logf("heap at end      : %.1f MB (delta %+.2f MB)",
		float64(m1.HeapAlloc)/1e6, float64(int64(m1.HeapAlloc)-int64(base))/1e6)
	t.Logf("total allocated over the run: %.1f MB, %d GC cycles",
		float64(m1.TotalAlloc-m0.TotalAlloc)/1e6, m1.NumGC-m0.NumGC)
	t.Logf("CPU still executing at PC=%06x", sys.CPU.PC)
	if sys.CPU.Halted {
		t.Errorf("CPU halted during the soak")
	}
}
