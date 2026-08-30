package neogeo

import (
	"fmt"

	"github.com/gregcmartin/goneogeo/internal/crypt"
	"github.com/gregcmartin/goneogeo/internal/romset"
)

func init() { ProtectionHook = applyProtection }

// applyProtection decrypts a cartridge and installs any runtime handlers it
// needs, such as the SMA's own bank register decoder.
func applyProtection(s *System, set *romset.Set) error {
	scheme, known := crypt.SchemeFor(set.Game.Cart)
	if !known {
		return fmt.Errorf("%s uses %q protection, which this build does not implement yet",
			set.Game.Name, set.Game.Cart)
	}
	if scheme.Playable() {
		// The ROMs are in the clear; only a protected feature is missing.
		Warnf("%s has a protection chip that is not emulated; the game runs "+
			"but some features may misbehave", set.Game.Name)
	}

	scheme.Apply(set.Game.Name, set.P, set.C, set.S, set.MC, set.M, set.VA)

	// The decryption may have produced the fix layer and Z80 program, so
	// re-point the hardware at the current slices.
	s.Video.FixCart = set.S
	s.Video.SetSpriteROM(set.C)
	s.M = set.M
	if scheme.FixBank != 0 {
		s.Video.FixBankType = scheme.FixBank
	}

	if scheme.Runtime == "kof98" {
		prot := crypt.NewKOF98Prot(set.P)
		s.ProtWrite = func(addr uint32, data uint16) bool {
			if addr&0xfffffe == 0x20aaaa {
				prot.Write(data)
				return true
			}
			return false
		}
		s.ProtRead = func(addr uint32) (uint16, bool) {
			if addr >= 0x100 && addr <= 0x103 {
				return prot.Read(int(addr>>1) & 1), true
			}
			return 0, false
		}
	}

	// SMA cartridges decode the bank register themselves.
	if crypt.HasSMA(set.Game.Name) {
		name := set.Game.Name
		s.BankHandler = func(addr uint32, data uint16) uint32 {
			if base, ok := crypt.SMABankAddress(name, data); ok {
				return base
			}
			return s.bankBase
		}
	}
	return nil
}
