package neogeo

import (
	"testing"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

// TestSRAMUse reports whether a cartridge writes MVS backup RAM, which goneo
// currently keeps in memory only.
func TestSRAMUse(t *testing.T) {
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	set, _ := romset.Open(*cartFlag)
	bios, _ := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}
	for f := 0; f < *framesArg; f++ {
		sys.RunFrame()
	}
	nonzero := 0
	for _, b := range sys.SRAM {
		if b != 0 {
			nonzero++
		}
	}
	t.Logf("backup RAM: %d of %d bytes written, unlocked=%v", nonzero, len(sys.SRAM), sys.saveRAMUnlocked)
	if nonzero > 0 {
		t.Logf("this cartridge uses backup RAM, so high scores and settings")
		t.Logf("are lost when goneo exits - persistence is not implemented")
	}
}
