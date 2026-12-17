package crypt

// KOF98 ships its program ROM shuffled by an Altera chip on the cartridge,
// and answers a small challenge at runtime.

// KOF98Decrypt unshuffles the program ROM in place.
func KOF98Decrypt(rom []uint8) {
	if len(rom) < 0x600000 {
		return
	}
	sec := [8]int{0x000000, 0x100000, 0x000004, 0x100004, 0x10000a, 0x00000a, 0x10000e, 0x00000e}
	pos := [4]int{0x000, 0x004, 0x00a, 0x00e}

	dst := make([]uint8, 0x200000)
	copy(dst, rom[:0x200000])

	for i := 0x800; i < 0x100000; i += 0x200 {
		for j := 0; j < 0x100; j += 0x10 {
			for k := 0; k < 16; k += 2 {
				copy(rom[i+j+k:i+j+k+2], dst[i+j+sec[k/2]+0x100:])
				copy(rom[i+j+k+0x100:i+j+k+0x102], dst[i+j+sec[k/2]:])
			}
			switch {
			case i >= 0x080000 && i < 0x0c0000:
				for k := 0; k < 4; k++ {
					copy(rom[i+j+pos[k]:i+j+pos[k]+2], dst[i+j+pos[k]:])
					copy(rom[i+j+pos[k]+0x100:i+j+pos[k]+0x102], dst[i+j+pos[k]+0x100:])
				}
			case i >= 0x0c0000:
				for k := 0; k < 4; k++ {
					copy(rom[i+j+pos[k]:i+j+pos[k]+2], dst[i+j+pos[k]+0x100:])
					copy(rom[i+j+pos[k]+0x100:i+j+pos[k]+0x102], dst[i+j+pos[k]:])
				}
			}
		}
		copy(rom[i:i+2], dst[i:])
		copy(rom[i+2:i+4], dst[i+0x100000:])
		copy(rom[i+0x100:i+0x102], dst[i+0x100:])
		copy(rom[i+0x102:i+0x104], dst[i+0x100100:])
	}
	// The banked half slides down over the scratch area.
	copy(rom[0x100000:0x500000], rom[0x200000:0x600000])
}

// KOF98Prot is the tiny challenge-response the cartridge implements.
type KOF98Prot struct {
	Mode       int // live challenge state, saved with the machine
	defaultROM [2]uint16
}

// NewKOF98Prot captures the two words the game normally reads at $100.
func NewKOF98Prot(rom []uint8) *KOF98Prot {
	p := &KOF98Prot{}
	if len(rom) >= 0x104 {
		p.defaultROM[0] = uint16(rom[0x100])<<8 | uint16(rom[0x101])
		p.defaultROM[1] = uint16(rom[0x102])<<8 | uint16(rom[0x103])
	}
	return p
}

// Write handles the trigger at $20AAAA.
func (p *KOF98Prot) Write(data uint16) {
	switch data {
	case 0x0090:
		p.Mode = 1
	case 0x00f0:
		p.Mode = 2
	}
}

// Read answers a read of $000100 or $000102.
func (p *KOF98Prot) Read(word int) uint16 {
	switch p.Mode {
	case 1:
		if word == 0 {
			return 0x00c2
		}
		return 0x00fd
	case 2:
		if word == 0 {
			return 0x4e45
		}
		return 0x4f2d
	}
	return p.defaultROM[word&1]
}
