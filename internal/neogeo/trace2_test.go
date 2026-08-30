package neogeo

import (
	"flag"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/m68k"
	"github.com/gregcmartin/goneogeo/internal/romset"
)

var stopPC = flag.Uint("stoppc", 0, "record the instruction history leading to this PC")
var histN = flag.Int("histn", 120, "how many instructions of history to print")

// TestPathTo prints the instruction history immediately before the program
// first reaches a given address.
func TestPathTo(t *testing.T) {
	if *cartFlag == "" || *stopPC == 0 {
		t.Skip("need -cart and -stoppc")
	}
	set, _ := romset.Open(*cartFlag)
	bios, _ := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}

	type snap struct {
		pc uint32
		d  [8]uint32
		a  [8]uint32
		sr uint16
	}
	ring := make([]snap, *histN)
	pos := 0
	done := false
	target := uint32(*stopPC)

	sys.CPU.OnStep = func(c *m68k.CPU) {
		if done {
			return
		}
		if c.PC&0xffffff == target {
			done = true
			return
		}
		ring[pos%len(ring)] = snap{pc: c.PC & 0xffffff, d: c.D, a: c.A, sr: c.SR()}
		pos++
	}

	for f := 0; f < *framesArg && !done; f++ {
		sys.RunFrame()
	}
	if !done {
		t.Fatalf("never reached %06x", target)
	}

	// Print only control-flow changes so loops do not drown out the path.
	t.Logf("control flow into %06x (last %d instructions):", target, len(ring))
	start := pos - len(ring)
	if start < 0 {
		start = 0
	}
	var prev uint32
	for i := start; i < pos; i++ {
		s := ring[i%len(ring)]
		delta := int64(s.pc) - int64(prev)
		if i > start && delta >= 0 && delta <= 8 {
			prev = s.pc
			continue
		}
		t.Logf("  %06x sr=%04x d0=%08x d1=%08x d2=%08x d7=%08x a0=%08x a1=%08x a2=%08x",
			s.pc, s.sr, s.d[0], s.d[1], s.d[2], s.d[7], s.a[0], s.a[1], s.a[2])
		prev = s.pc
	}
}
