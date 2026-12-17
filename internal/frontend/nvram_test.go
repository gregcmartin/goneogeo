package frontend

import (
	"flag"
	"os"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/appdata"
	"github.com/gregcmartin/goneogeo/internal/neogeo"
	"github.com/gregcmartin/goneogeo/internal/romset"
)

var (
	cartFlag = flag.String("cart", "", "cartridge zip to exercise")
	biosFlag = flag.String("bios", "", "bios zip")
)

// TestNVRAMRoundTrip runs a cartridge until it writes backup RAM, saves it,
// then checks a freshly built machine comes back with the same contents.
func TestNVRAMRoundTrip(t *testing.T) {
	isolateData(t)
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	build := func() *neogeo.System {
		set, err := romset.Open(*cartFlag)
		if err != nil {
			t.Fatal(err)
		}
		bios, err := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
		if err != nil && len(bios.Main) == 0 {
			t.Fatal(err)
		}
		sys, err := neogeo.Build(set, bios, neogeo.Config{})
		if err != nil {
			t.Fatal(err)
		}
		return sys
	}

	const game = "goneo-nvram-test"
	path, err := appdata.NVRAMPath(game)
	if err != nil {
		t.Skip("cannot create the nvram directory here")
	}
	os.Remove(path)
	defer os.Remove(path)

	sys := build()
	for f := 0; f < 2000; f++ {
		sys.RunFrame()
	}
	written := 0
	for _, b := range sys.SRAM {
		if b != 0 {
			written++
		}
	}
	if written == 0 {
		t.Skip("this cartridge does not use backup RAM")
	}
	t.Logf("cartridge wrote %d bytes of backup RAM", written)

	if err := SaveNVRAM(sys, game); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("nvram file was not created: %v", err)
	}

	fresh := build()
	for _, b := range fresh.SRAM {
		if b != 0 {
			t.Fatal("a fresh machine should start with blank backup RAM")
		}
	}
	if err := LoadNVRAM(fresh, game); err != nil {
		t.Fatal(err)
	}
	if fresh.SRAM != sys.SRAM {
		t.Error("restored backup RAM does not match what was saved")
	} else {
		t.Logf("backup RAM survived a save and reload intact")
	}
}

// TestNVRAMBlankIsNotWritten checks a cartridge that never touches SRAM
// leaves no file behind.
func TestNVRAMBlankIsNotWritten(t *testing.T) {
	isolateData(t)
	const game = "goneo-blank-test"
	path, err := appdata.NVRAMPath(game)
	if err != nil {
		t.Skip("cannot create the nvram directory here")
	}
	os.Remove(path)
	sys := neogeo.New()
	if err := SaveNVRAM(sys, game); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		os.Remove(path)
		t.Error("blank backup RAM should not have been written")
	}
}

// TestNVRAMMissingFileIsFine checks a first run is not an error.
func TestNVRAMMissingFileIsFine(t *testing.T) {
	isolateData(t)
	sys := neogeo.New()
	if err := LoadNVRAM(sys, "goneo-definitely-not-present"); err != nil {
		t.Errorf("a missing nvram file should not be an error: %v", err)
	}
}
