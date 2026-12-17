// Package session shares cartridge loading, audio and persistent data between frontends.
package session

import (
	"fmt"

	"github.com/gregcmartin/goneogeo/internal/biosdata"
	"github.com/gregcmartin/goneogeo/internal/neogeo"
	"github.com/gregcmartin/goneogeo/internal/romset"
)

// Open loads a set with the same BIOS search order and fallbacks on every platform.
func Open(path, biosPath, region string) (*romset.Set, *romset.BIOS, []string, error) {
	set, err := romset.Open(path)
	if err != nil {
		return nil, nil, nil, err
	}

	embedded := make([]romset.MemFile, 0, 8)
	for _, f := range biosdata.Files() {
		embedded = append(embedded, romset.MemFile{Name: f.Name, Data: f.Data, CRC: f.CRC})
	}

	bios, err := romset.LoadBIOS(path, biosPath, region, embedded)
	if err != nil && len(bios.Main) == 0 {
		return nil, nil, nil, fmt.Errorf("no BIOS found: %w", err)
	}

	// Fill in the two data-only ROMs if the set did not provide them.
	generated := []string{}
	if len(bios.Zoom) == 0 {
		bios.Zoom = neogeo.GenerateZoomTable()
		generated = append(generated, "shrink table")
	}
	if len(bios.SFix) == 0 {
		bios.SFix = neogeo.GenerateFixFont()
		generated = append(generated, "BIOS font")
	}

	return set, bios, generated, nil
}
