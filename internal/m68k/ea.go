package m68k

// Effective address operand kinds.
const (
	eaDataReg = iota
	eaAddrReg
	eaMem
	eaImm
)

type ea struct {
	kind uint8
	reg  int
	addr uint32
	imm  uint32
}

// sizeBytes maps a size selector to its operand width.
var sizeBytes = [3]uint32{1, 2, 4}

// eaCycleTable[mode][size] is the extra cycle cost of computing an effective
// address. Mode 8..12 are the mode-7 sub-modes (.W, .L, PC-disp, PC-index, imm).
var eaCycleTable = [13][3]int64{
	/* Dn        */ {0, 0, 0},
	/* An        */ {0, 0, 0},
	/* (An)      */ {4, 4, 8},
	/* (An)+     */ {4, 4, 8},
	/* -(An)     */ {6, 6, 10},
	/* (d16,An)  */ {8, 8, 12},
	/* (d8,An,X) */ {10, 10, 14},
	/* --------- */ {0, 0, 0},
	/* (xxx).W   */ {8, 8, 12},
	/* (xxx).L   */ {12, 12, 16},
	/* (d16,PC)  */ {8, 8, 12},
	/* (d8,PC,X) */ {10, 10, 14},
	/* #imm      */ {4, 4, 8},
}

// eaCost returns the addressing-mode cycle cost.
func eaCost(mode, reg uint16, size int) int64 {
	if mode == 7 {
		if reg > 4 {
			return 0
		}
		return eaCycleTable[8+reg][size]
	}
	return eaCycleTable[mode][size]
}

// extIndex evaluates a brief extension word and returns the indexed address.
func (c *CPU) extIndex(base uint32) uint32 {
	ext := uint32(c.fetch())
	var idx uint32
	if ext&0x8000 != 0 {
		idx = c.A[(ext>>12)&7]
	} else {
		idx = c.D[(ext>>12)&7]
	}
	if ext&0x0800 == 0 {
		idx = uint32(int32(int16(uint16(idx)))) // sign-extended word
	}
	// Scale is a 68020+ feature; the 68000 ignores bits 10-9.
	disp := uint32(int32(int8(uint8(ext))))
	return base + idx + disp
}

// preDec applies an ordinary pre-decrement.
func (c *CPU) preDec(reg uint16, size int) uint32 {
	n := sizeBytes[size]
	if reg == 7 && size == Byte {
		n = 2 // the stack pointer always stays word aligned
	}
	c.A[reg] -= n
	return c.A[reg]
}

// preDecSplit is the pre-decrement used where a long operand is transferred
// low word first: every write, plus the ADDX/SUBX reads. It decrements twice,
// so a misaligned intermediate address is what the fault reports.
func (c *CPU) preDecSplit(reg uint16, size int, read bool) uint32 {
	if size != Long {
		return c.preDec(reg, size)
	}
	c.A[reg] -= 2
	if c.A[reg]&1 != 0 {
		panic(busFault{addr: c.A[reg], read: read, prog: false})
	}
	c.A[reg] -= 2
	return c.A[reg]
}

// eaDecode resolves an effective address for an operation that reads it.
func (c *CPU) eaDecode(mode, reg uint16, size int) ea {
	return c.eaDecodeRW(mode, reg, size, true)
}

// eaDecodeW resolves a write-only destination, which changes how a fault on
// a misaligned pre-decrement is reported.
func (c *CPU) eaDecodeW(mode, reg uint16, size int) ea {
	return c.eaDecodeRW(mode, reg, size, false)
}

func (c *CPU) eaDecodeRW(mode, reg uint16, size int, read bool) ea {
	switch mode {
	case 0:
		return ea{kind: eaDataReg, reg: int(reg)}
	case 1:
		return ea{kind: eaAddrReg, reg: int(reg)}
	case 2:
		return ea{kind: eaMem, addr: c.A[reg]}
	case 3:
		addr := c.A[reg]
		n := sizeBytes[size]
		if reg == 7 && size == Byte {
			n = 2 // the stack pointer always stays word aligned
		}
		c.A[reg] += n
		return ea{kind: eaMem, addr: addr}
	case 4:
		if read {
			return ea{kind: eaMem, addr: c.preDec(reg, size)}
		}
		return ea{kind: eaMem, addr: c.preDecSplit(reg, size, false)}
	case 5:
		disp := uint32(int32(int16(c.fetch())))
		return ea{kind: eaMem, addr: c.A[reg] + disp}
	case 6:
		return ea{kind: eaMem, addr: c.extIndex(c.A[reg])}
	case 7:
		switch reg {
		case 0:
			return ea{kind: eaMem, addr: uint32(int32(int16(c.fetch())))}
		case 1:
			return ea{kind: eaMem, addr: c.fetch32()}
		case 2:
			base := c.PC
			disp := uint32(int32(int16(c.fetch())))
			return ea{kind: eaMem, addr: base + disp}
		case 3:
			base := c.PC
			return ea{kind: eaMem, addr: c.extIndex(base)}
		case 4:
			switch size {
			case Byte:
				return ea{kind: eaImm, imm: uint32(c.fetch()) & 0xff}
			case Word:
				return ea{kind: eaImm, imm: uint32(c.fetch())}
			default:
				return ea{kind: eaImm, imm: c.fetch32()}
			}
		}
	}
	return ea{kind: eaImm, imm: 0}
}

// eaLoad reads the operand an ea refers to.
func (c *CPU) eaLoad(e ea, size int) uint32 {
	switch e.kind {
	case eaDataReg:
		return maskSize(c.D[e.reg], size)
	case eaAddrReg:
		return maskSize(c.A[e.reg], size)
	case eaImm:
		return e.imm
	default:
		return c.readSize(e.addr, size)
	}
}

// eaStore writes back through an ea.
func (c *CPU) eaStore(e ea, size int, v uint32) {
	switch e.kind {
	case eaDataReg:
		c.D[e.reg] = insertSize(c.D[e.reg], size, v)
	case eaAddrReg:
		// Writes to an address register are always full 32-bit, sign extended.
		if size == Word {
			c.A[e.reg] = uint32(int32(int16(uint16(v))))
		} else {
			c.A[e.reg] = v
		}
	case eaImm:
		// no destination
	default:
		c.writeSize(e.addr, size, v)
	}
}

// maskSize truncates a value to the given operand size.
func maskSize(v uint32, size int) uint32 {
	switch size {
	case Byte:
		return v & 0xff
	case Word:
		return v & 0xffff
	default:
		return v
	}
}

// insertSize replaces the low bits of orig with v, preserving the rest.
func insertSize(orig uint32, size int, v uint32) uint32 {
	switch size {
	case Byte:
		return orig&0xffffff00 | v&0xff
	case Word:
		return orig&0xffff0000 | v&0xffff
	default:
		return v
	}
}

// signExtend widens a size-limited value to a signed 32-bit quantity.
func signExtend(v uint32, size int) int32 {
	switch size {
	case Byte:
		return int32(int8(uint8(v)))
	case Word:
		return int32(int16(uint16(v)))
	default:
		return int32(v)
	}
}

// msb returns the sign bit mask for a size.
func msbMask(size int) uint32 {
	switch size {
	case Byte:
		return 0x80
	case Word:
		return 0x8000
	default:
		return 0x80000000
	}
}

// isNeg reports whether the size-limited value has its sign bit set.
func isNeg(v uint32, size int) bool { return v&msbMask(size) != 0 }
