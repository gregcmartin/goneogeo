package crypt

import "testing"

// TestSchemesExerciseAllPaths runs every known scheme over synthetic ROMs.
// It cannot prove the keys are right without encrypted images, but it does
// prove the address arithmetic stays in bounds for every size the real sets
// use, which is where this kind of code goes wrong.
func TestSchemesExerciseAllPaths(t *testing.T) {
	sizes := []int{0x100000, 0x800000, 0x1000000, 0x2000000, 0x4000000}
	for cart, s := range schemes {
		for _, size := range sizes {
			prog := make([]uint8, 0x900000)
			sprites := make([]uint8, size)
			fixed := make([]uint8, 0x80000)
			audioCrypt := make([]uint8, 0x80000)
			audio := make([]uint8, 0x90000)
			adpcm := make([]uint8, 0x400000)
			for i := range sprites {
				sprites[i] = uint8(i * 7)
			}
			for i := range prog {
				prog[i] = uint8(i * 3)
			}
			name := "kof99"
			if s.SMA != "" {
				name = s.SMA
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s at sprite size %#x: %v", cart, size, r)
					}
				}()
				s.Apply(name, prog, sprites, fixed, audioCrypt, audio, adpcm)
			}()
		}
	}
}

// TestSMABankAddresses checks every SMA cart decodes all 64 register values
// into an offset inside the program ROM.
func TestSMABankAddresses(t *testing.T) {
	for name, cfg := range smaConfigs {
		for v := 0; v < 0x10000; v++ {
			addr, ok := SMABankAddress(name, uint16(v))
			if !ok {
				t.Fatalf("%s: not recognised as SMA", name)
			}
			if addr < 0x100000 || addr >= 0x900000 {
				t.Errorf("%s: register %04x gave out-of-range bank %06x", name, v, addr)
			}
		}
		if len(cfg.bankOffs) == 0 {
			t.Errorf("%s: no bank offsets", name)
		}
	}
}

// TestBitswap checks the bit gathering helper against hand-worked values.
func TestBitswap(t *testing.T) {
	// Reversing the low four bits of 0b1011 gives 0b1101.
	if got := bitswap(0b1011, 0, 1, 2, 3); got != 0b1101 {
		t.Errorf("bitswap = %04b, want 1101", got)
	}
	// Selecting the same bit repeatedly replicates it.
	if got := bitswap(1, 0, 0, 0); got != 0b111 {
		t.Errorf("bitswap = %03b, want 111", got)
	}
}
