package neogeo

import (
	"fmt"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

// TestRTCCallers reports which BIOS code drives the calendar port and what it
// sends, together with the surrounding control flow.
func TestRTCCallers(t *testing.T) {
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	set, _ := romset.Open(*cartFlag)
	bios, _ := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	sys.IOTrace = func(addr uint32, v uint16, mask uint16) {
		if off := (addr >> 1) & 0x7f; off&0x78 == 0x28 && mask&0x00ff != 0 && len(lines) < 60 {
			lines = append(lines, fmt.Sprintf("pc=%06x  data=%02x (din=%d clk=%d stb=%d)",
				sys.CPU.PC&0xffffff, uint8(v), v&1, (v>>1)&1, (v>>2)&1))
		}
	}
	for f := 0; f < 400; f++ {
		sys.RunFrame()
	}
	for _, l := range lines {
		t.Log(l)
	}
}
