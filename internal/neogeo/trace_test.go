package neogeo

import (
	"sort"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/m68k"
	"github.com/gregcmartin/goneogeo/internal/romset"
)

// TestPCTrace samples where the program spends its time at the real clock
// rate, which is how a stalled boot gets located.
func TestPCTrace(t *testing.T) {
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	set, _ := romset.Open(*cartFlag)
	bios, _ := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}

	hist := map[uint32]int{}
	sys.CPU.OnStep = func(c *m68k.CPU) { hist[c.PC&0xffffff]++ }

	for f := 0; f < *framesArg; f++ {
		sys.RunFrame()
	}

	type kv struct {
		pc uint32
		n  int
	}
	var top []kv
	for k, v := range hist {
		top = append(top, kv{k, v})
	}
	sort.Slice(top, func(i, j int) bool { return top[i].n > top[j].n })
	t.Logf("distinct PCs executed: %d", len(top))
	t.Logf("hottest PCs:")
	for i := 0; i < 20 && i < len(top); i++ {
		t.Logf("  %06x  %d", top[i].pc, top[i].n)
	}
	t.Logf("SR=%04x A7=%08x D=%08x %08x %08x A=%08x %08x %08x",
		sys.CPU.SR(), sys.CPU.A[7], sys.CPU.D[0], sys.CPU.D[1], sys.CPU.D[2],
		sys.CPU.A[0], sys.CPU.A[1], sys.CPU.A[2])
}
