package neogeo

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"

	"github.com/gregcmartin/goneogeo/internal/romset"
	"github.com/gregcmartin/goneogeo/internal/ym2610"
)

// Config selects optional behaviour when building a machine.
type Config struct {
	// Region is the BIOS territory tag, e.g. "us", "japan", "euro".
	Region string
}

// Build assembles a runnable system from a cartridge and a BIOS.
func Build(set *romset.Set, bios *romset.BIOS, _ Config) (*System, error) {
	if len(bios.Main) == 0 {
		return nil, fmt.Errorf("no system BIOS available")
	}
	if len(bios.Zoom) < 0x10000 {
		return nil, fmt.Errorf("missing or incomplete sprite shrink table (000-lo.lo)")
	}

	s := New()
	s.ROM = set.P
	s.BIOS = bios.Main
	s.M = set.M
	s.SM1 = bios.SM1

	ym := ym2610.New(YMClock, AudioClock)
	ym.ROMA = set.VA
	ym.ROMB = set.VB
	s.Sound = ym
	s.YM = ym

	s.Video.FixCart = set.S
	s.Video.FixBios = bios.SFix
	s.Video.ZoomY = bios.Zoom
	if err := ApplyProtection(s, set); err != nil {
		return nil, err
	}

	// Identify the assembled content, independent of filenames and ZIP
	// compression. Include firmware and length delimiters between regions.
	h := sha256.New()
	for _, region := range [][]byte{set.P, set.C, set.S, set.M, set.VA, set.VB, bios.Main, bios.SM1, bios.Zoom, bios.SFix} {
		h.Write(binary.LittleEndian.AppendUint64(nil, uint64(len(region))))
		h.Write(region)
	}
	h.Sum(s.ROMID[:0])
	s.Video.SetSpriteROM(set.C)
	s.Reset()
	return s, nil
}

// Warnf reports a non-fatal compatibility note. The frontend replaces it to
// surface warnings in the UI.
var Warnf = func(format string, args ...any) {}
