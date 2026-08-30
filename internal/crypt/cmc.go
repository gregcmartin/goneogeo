// Package crypt implements the cartridge protection and encryption schemes
// SNK used on later Neo Geo carts: the CMC42/CMC50 graphics scramblers, the
// CMC50 audio ROM scrambler, the SMA program scramblers, PCM2 sample
// decryption and the NEO-PVC bank controller.
package crypt

// cmcTables selects between the CMC42 and CMC50 key sets.
type cmcTables struct {
	type0t03      *[256]uint8
	type0t12      *[256]uint8
	type1t03      *[256]uint8
	type1t12      *[256]uint8
	addr8_15xor1  *[256]uint8
	addr8_15xor2  *[256]uint8
	addr16_23xor1 *[256]uint8
	addr16_23xor2 *[256]uint8
	addr0_7xor    *[256]uint8
}

var cmc42 = cmcTables{
	&kof99Type0T03, &kof99Type0T12, &kof99Type1T03, &kof99Type1T12,
	&kof99Address815Xor1, &kof99Address815Xor2,
	&kof99Address1623Xor1, &kof99Address1623Xor2, &kof99Address07Xor,
}

var cmc50 = cmcTables{
	&kof2000Type0T03, &kof2000Type0T12, &kof2000Type1T03, &kof2000Type1T12,
	&kof2000Address815Xor1, &kof2000Address815Xor2,
	&kof2000Address1623Xor1, &kof2000Address1623Xor2, &kof2000Address07Xor,
}

// decryptPair recovers two bytes of a four-byte group.
func (t *cmcTables) decryptPair(c0, c1 uint8, table0hi, table0lo, table1 *[256]uint8, base int, invert bool) (uint8, uint8) {
	tmp := table1[(base&0xff)^int(t.addr0_7xor[(base>>8)&0xff])]
	xor0 := table0hi[(base>>8)&0xff]&0xfe | tmp&0x01
	xor1 := tmp&0xfe | table0lo[(base>>8)&0xff]&0x01
	if invert {
		return c1 ^ xor0, c0 ^ xor1
	}
	return c0 ^ xor0, c1 ^ xor1
}

// gfxDecrypt undoes the CMC scrambling of a sprite ROM in place. The data is
// unscrambled first, then the address bus permutation is reversed.
func (t *cmcTables) gfxDecrypt(rom []uint8, extraXor int) {
	size := len(rom)
	buf := make([]uint8, size)

	for rpos := 0; rpos < size/4; rpos++ {
		i := 4 * rpos
		buf[i+0], buf[i+3] = t.decryptPair(rom[i+0], rom[i+3],
			t.type0t03, t.type0t12, t.type1t03, rpos, (rpos>>8)&1 != 0)
		inv := ((rpos >> 16) ^ int(t.addr16_23xor2[(rpos>>8)&0xff])) & 1
		buf[i+1], buf[i+2] = t.decryptPair(rom[i+1], rom[i+2],
			t.type0t12, t.type0t03, t.type1t12, rpos, inv != 0)
	}

	for rpos := 0; rpos < size/4; rpos++ {
		baser := rpos ^ extraXor
		baser ^= int(t.addr8_15xor1[(baser>>16)&0xff]) << 8
		baser ^= int(t.addr8_15xor2[baser&0xff]) << 8
		baser ^= int(t.addr16_23xor1[baser&0xff]) << 16
		baser ^= int(t.addr16_23xor2[(baser>>8)&0xff]) << 16
		baser ^= int(t.addr0_7xor[(baser>>8)&0xff])

		switch size {
		case 0x3000000: // preisle2 has a short final bank
			if rpos < 0x2000000/4 {
				baser &= 0x2000000/4 - 1
			} else {
				baser = 0x2000000/4 + baser&(0x1000000/4-1)
			}
		case 0x6000000: // kf2k3pcb likewise
			if rpos < 0x4000000/4 {
				baser &= 0x4000000/4 - 1
			} else {
				baser = 0x4000000/4 + baser&(0x1000000/4-1)
			}
		default:
			baser &= size/4 - 1
		}

		copy(rom[4*rpos:4*rpos+4], buf[4*baser:4*baser+4])
	}
}

// CMC42GfxDecrypt decrypts a CMC42 protected sprite ROM.
func CMC42GfxDecrypt(rom []uint8, extraXor int) { cmc42.gfxDecrypt(rom, extraXor) }

// CMC50GfxDecrypt decrypts a CMC50 protected sprite ROM.
func CMC50GfxDecrypt(rom []uint8, extraXor int) { cmc50.gfxDecrypt(rom, extraXor) }

// SFixDecrypt extracts the fix layer tiles, which these carts store in the
// tail of the sprite ROM rather than in a separate S ROM.
func SFixDecrypt(rom []uint8, fixed []uint8) {
	n := len(fixed)
	src := rom[len(rom)-n:]
	for i := 0; i < n; i++ {
		fixed[i] = src[(i&^0x1f)+((i&7)<<2)+((^i&8)>>2)+((i&0x10)>>4)]
	}
}

// bitswap gathers bits of v in the order given, most significant first.
func bitswap(v uint32, bits ...uint) uint32 {
	var out uint32
	for _, b := range bits {
		out = out<<1 | (v>>b)&1
	}
	return out
}

// generateCS16 is the checksum the M1 scrambler derives its key from.
func generateCS16(rom []uint8, size int) uint16 {
	var cs uint16
	for i := 0; i < size && i < len(rom); i++ {
		cs += uint16(rom[i])
	}
	return cs
}

// m1AddressScramble maps a decrypted address to its encrypted location.
func m1AddressScramble(address int, key uint16) int {
	block := (address >> 16) & 7
	aux := uint32(address & 0xffff)

	aux ^= bitswap(uint32(key), 12, 0, 2, 4, 8, 15, 7, 13, 10, 1, 3, 6, 11, 9, 14, 5)

	p := &m1Perm[block]
	aux = bitswap(aux,
		uint(p[15]), uint(p[14]), uint(p[13]), uint(p[12]),
		uint(p[11]), uint(p[10]), uint(p[9]), uint(p[8]),
		uint(p[7]), uint(p[6]), uint(p[5]), uint(p[4]),
		uint(p[3]), uint(p[2]), uint(p[1]), uint(p[0]))

	aux ^= uint32(m1Address07Xor[(aux>>8)&0xff])
	aux ^= uint32(m1Address815Xor[aux&0xff]) << 8
	aux = bitswap(aux, 7, 15, 14, 6, 5, 13, 12, 4, 11, 3, 10, 2, 9, 1, 8, 0)

	return block<<16 | int(aux)
}

// CMC50M1Decrypt unscrambles an encrypted Z80 program and lays it out the way
// the audio banking expects: the first 64KB repeated, then the whole image.
func CMC50M1Decrypt(encrypted []uint8, audio []uint8) {
	const romSize = 0x80000
	if len(encrypted) < romSize {
		grown := make([]uint8, romSize)
		copy(grown, encrypted)
		encrypted = grown
	}
	buf := make([]uint8, romSize)
	key := generateCS16(encrypted, 0x10000)
	for i := 0; i < romSize; i++ {
		buf[i] = encrypted[m1AddressScramble(i, key)]
	}
	copy(encrypted, buf)

	if len(audio) >= 0x10000 {
		copy(audio, buf[:0x10000])
	}
	if len(audio) >= 0x90000 {
		copy(audio[0x10000:], buf)
	}
}
