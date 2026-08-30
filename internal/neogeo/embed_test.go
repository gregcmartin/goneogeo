package neogeo

import (
	"testing"

	"github.com/gregcmartin/goneogeo/internal/biosdata"
	"github.com/gregcmartin/goneogeo/internal/romset"
)

// TestBootEmbedded boots a cartridge using only the BIOS compiled into the
// binary, which is the path a distributed single-file build takes.
func TestBootEmbedded(t *testing.T) {
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	set, err := romset.Open(*cartFlag)
	if err != nil {
		t.Fatal(err)
	}
	var embedded []romset.MemFile
	for _, f := range biosdata.Files() {
		embedded = append(embedded, romset.MemFile{Name: f.Name, Data: f.Data, CRC: f.CRC})
	}
	bios, err := romset.LoadBIOS("", "", "", embedded)
	if err != nil && len(bios.Main) == 0 {
		t.Fatalf("no embedded BIOS: %v", err)
	}
	if len(bios.Zoom) == 0 {
		bios.Zoom = GenerateZoomTable()
	}
	if len(bios.SFix) == 0 {
		bios.SFix = GenerateFixFont()
	}
	t.Logf("BIOS %q from %q (sfix=%d sm1=%d zoom=%d)", bios.Tag, bios.Source,
		len(bios.SFix), len(bios.SM1), len(bios.Zoom))

	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}
	for f := 0; f < *framesArg; f++ {
		// NeoOpenBIOS presents its boot menu instead of launching a cartridge
		// automatically. Tap button A after the menu has initialized.
		if f == 90 {
			sys.P1 &^= InA
		}
		if f == 92 {
			sys.P1 |= InA
		}
		sys.RunFrame()
	}
	colours := map[uint32]bool{}
	fr := sys.Frame()
	for i := 0; i < len(fr); i += 4 {
		colours[uint32(fr[i])<<16|uint32(fr[i+1])<<8|uint32(fr[i+2])] = true
	}
	t.Logf("after %d frames: PC=%06x, %d colours on screen", *framesArg, sys.CPU.PC, len(colours))
	if sys.CPU.PC >= 0xc00000 {
		t.Errorf("still executing BIOS code at %06x; the cartridge never started", sys.CPU.PC)
	}
	if len(colours) < 4 {
		t.Errorf("screen has only %d colours", len(colours))
	}
}
