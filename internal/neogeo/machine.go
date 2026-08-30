package neogeo

import (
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
	if len(bios.Zoom) == 0 {
		return nil, fmt.Errorf("missing sprite shrink table (000-lo.lo)")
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

	s.Video.SetSpriteROM(set.C)
	s.Video.FixCart = set.S
	s.Video.FixBios = bios.SFix
	s.Video.ZoomY = bios.Zoom
	if err := ApplyProtection(s, set); err != nil {
		return nil, err
	}

	s.Reset()
	return s, nil
}

// Warnf reports a non-fatal compatibility note. The frontend replaces it to
// surface warnings in the UI.
var Warnf = func(format string, args ...any) {}
