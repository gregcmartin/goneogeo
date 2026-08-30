package crypt

// The SMA chip sits between the 68000 and the program ROM. It permutes data
// lines across the whole image, permutes address lines inside the banked
// area, and hides the unbanked first 768KB somewhere in the banked region.
// It also owns the bank register, decoding a scrambled value through its own
// offset table.

// getWord and putWord access the big-endian program image.
func getWord(rom []uint8, i uint32) uint16 {
	o := i * 2
	if int(o)+1 >= len(rom) {
		return 0
	}
	return uint16(rom[o])<<8 | uint16(rom[o+1])
}

func putWord(rom []uint8, i uint32, v uint16) {
	o := i * 2
	if int(o)+1 >= len(rom) {
		return
	}
	rom[o] = uint8(v >> 8)
	rom[o+1] = uint8(v)
}

// SMADecrypt undoes the SMA scrambling of a program ROM in place.
func SMADecrypt(name string, rom []uint8) bool {
	cfg := smaConfigs[name]
	if cfg == nil {
		return false
	}
	const bankBase = 0x100000 / 2 // word index of the banked area

	// Data lines, over the whole banked image.
	for i := uint32(0); i < 0x800000/2; i++ {
		idx := bankBase + i
		putWord(rom, idx, uint16(bitswap(uint32(getWord(rom, idx)), cfg.dataBits...)))
	}

	// kof2000 permutes block addresses before relocating the fixed part;
	// the others do it afterwards. The order matters because the fixed part
	// is copied out of the banked region.
	if name == "kof2000" {
		smaBlockShuffle(rom, bankBase, cfg)
		smaRelocate(rom, cfg)
		return true
	}
	smaRelocate(rom, cfg)
	smaBlockShuffle(rom, bankBase, cfg)
	return true
}

// smaRelocate rebuilds the unbanked first 768KB.
func smaRelocate(rom []uint8, cfg *smaConfig) {
	src := cfg.fixedSrc / 2
	tmp := make([]uint16, 0x0c0000/2)
	for i := uint32(0); i < 0x0c0000/2; i++ {
		tmp[i] = getWord(rom, src+bitswap(i, cfg.fixedBits...))
	}
	for i, v := range tmp {
		putWord(rom, uint32(i), v)
	}
}

// smaBlockShuffle permutes addresses within each block of the banked area.
func smaBlockShuffle(rom []uint8, base uint32, cfg *smaConfig) {
	if cfg.blockSize == 0 {
		return
	}
	words := cfg.blockSize / 2
	buf := make([]uint16, words)
	for i := uint32(0); i < cfg.blockLimit/2; i += words {
		for j := uint32(0); j < words; j++ {
			buf[j] = getWord(rom, base+i+j)
		}
		for j := uint32(0); j < words; j++ {
			putWord(rom, base+i+j, buf[bitswap(j, cfg.blockBits...)])
		}
	}
}

// SMABankAddress decodes a write to the SMA bank register into a program ROM
// offset, or reports false if this cartridge has no SMA.
func SMABankAddress(name string, data uint16) (uint32, bool) {
	cfg := smaConfigs[name]
	if cfg == nil {
		return 0, false
	}
	idx := bitswap(uint32(data), cfg.bankBits...)
	if int(idx) >= len(cfg.bankOffs) {
		idx = 0
	}
	return 0x100000 + cfg.bankOffs[idx], true
}

// HasSMA reports whether a set name is an SMA cartridge.
func HasSMA(name string) bool { return smaConfigs[name] != nil }

// PCM2Decrypt undoes the NEO-PCM2 address scrambling of an ADPCM ROM. value
// is the block size the chip was strapped for.
func PCM2Decrypt(rom []uint8, value int) {
	if value <= 0 || len(rom) == 0 {
		return
	}
	words := value / 2
	buf := make([]uint16, words)
	get := func(i int) uint16 { return uint16(rom[i*2]) | uint16(rom[i*2+1])<<8 }
	put := func(i int, v uint16) { rom[i*2] = uint8(v); rom[i*2+1] = uint8(v >> 8) }

	for i := 0; i+words <= len(rom)/2; i += words {
		for j := 0; j < words; j++ {
			buf[j] = get(i + j)
		}
		for j := 0; j < words; j++ {
			put(i+j, buf[j^(value/4)])
		}
	}
}
