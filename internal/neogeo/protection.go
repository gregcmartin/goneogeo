package neogeo

import (
	"github.com/gregcmartin/goneogeo/internal/romset"
)

// ApplyProtection wires up whatever cartridge-specific decryption or bank
// handling a set needs. Plain "rom" carts need nothing.
func ApplyProtection(s *System, set *romset.Set) error {
	switch set.Game.Cart {
	case "rom", "":
		return nil
	}
	// Encrypted and protected carts are handled by the crypt package, which
	// registers itself through this hook.
	if ProtectionHook != nil {
		return ProtectionHook(s, set)
	}
	return nil
}

// ProtectionHook is installed by the crypt package so that the core does not
// depend on the (large) decryption tables unless they are needed.
var ProtectionHook func(s *System, set *romset.Set) error
