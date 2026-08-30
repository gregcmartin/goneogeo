package m68k

func sizeMask(size int) uint32 {
	switch size {
	case Byte:
		return 0xff
	case Word:
		return 0xffff
	default:
		return 0xffffffff
	}
}

// setLogicFlags applies the N/Z/V/C pattern shared by MOVE, AND, OR, EOR,
// NOT and TST.
func (c *CPU) setLogicFlags(v uint32, size int) {
	c.FlagN = isNeg(v, size)
	c.FlagZ = maskSize(v, size) == 0
	c.FlagV = false
	c.FlagC = false
}

func (c *CPU) aluAdd(src, dst uint32, size int) uint32 {
	m := sizeMask(size)
	s, d := src&m, dst&m
	r := (s + d) & m
	sm := msbMask(size)
	c.FlagC = uint64(s)+uint64(d) > uint64(m)
	c.FlagX = c.FlagC
	c.FlagV = (s^r)&(d^r)&sm != 0
	c.FlagN = r&sm != 0
	c.FlagZ = r == 0
	return r
}

func (c *CPU) aluSub(src, dst uint32, size int) uint32 {
	m := sizeMask(size)
	s, d := src&m, dst&m
	r := (d - s) & m
	sm := msbMask(size)
	c.FlagC = s > d
	c.FlagX = c.FlagC
	c.FlagV = (s^d)&(d^r)&sm != 0
	c.FlagN = r&sm != 0
	c.FlagZ = r == 0
	return r
}

// aluCmp is SUB without writeback and without touching X.
func (c *CPU) aluCmp(src, dst uint32, size int) {
	m := sizeMask(size)
	s, d := src&m, dst&m
	r := (d - s) & m
	sm := msbMask(size)
	c.FlagC = s > d
	c.FlagV = (s^d)&(d^r)&sm != 0
	c.FlagN = r&sm != 0
	c.FlagZ = r == 0
}

func (c *CPU) aluAddX(src, dst uint32, size int) uint32 {
	m := sizeMask(size)
	s, d := src&m, dst&m
	var x uint32
	if c.FlagX {
		x = 1
	}
	sum := uint64(s) + uint64(d) + uint64(x)
	r := uint32(sum) & m
	sm := msbMask(size)
	c.FlagC = sum > uint64(m)
	c.FlagX = c.FlagC
	c.FlagV = (s^r)&(d^r)&sm != 0
	c.FlagN = r&sm != 0
	if r != 0 {
		c.FlagZ = false
	}
	return r
}

func (c *CPU) aluSubX(src, dst uint32, size int) uint32 {
	m := sizeMask(size)
	s, d := src&m, dst&m
	var x uint32
	if c.FlagX {
		x = 1
	}
	r := (d - s - x) & m
	sm := msbMask(size)
	c.FlagC = uint64(s)+uint64(x) > uint64(d)
	c.FlagX = c.FlagC
	c.FlagV = (s^d)&(d^r)&sm != 0
	c.FlagN = r&sm != 0
	if r != 0 {
		c.FlagZ = false
	}
	return r
}

// abcd performs packed BCD addition with extend, matching the nibble-wise
// carry propagation of the real adder.
func (c *CPU) abcd(src, dst uint32) uint32 {
	var x uint32
	if c.FlagX {
		x = 1
	}
	binary := (src + dst + x) & 0xff

	lo := (src & 0x0f) + (dst & 0x0f) + x
	if lo > 9 {
		lo += 6
	}
	hi := ((src >> 4) & 0x0f) + ((dst >> 4) & 0x0f) + (lo >> 4)
	if hi > 9 {
		hi += 6
	}
	res := (hi&0x0f)<<4 | lo&0x0f

	carry := hi > 0x0f
	c.FlagC, c.FlagX = carry, carry
	// V is set when the decimal correction flipped the sign of the result.
	c.FlagV = ^binary&res&0x80 != 0
	c.FlagN = res&0x80 != 0
	if res != 0 {
		c.FlagZ = false
	}
	return res
}

// sbcd performs packed BCD subtraction with extend. The low nibble and the
// whole-byte borrows are corrected independently, which is what makes the
// non-BCD input cases come out the way the hardware does.
func (c *CPU) sbcd(src, dst uint32) uint32 {
	var x uint32
	if c.FlagX {
		x = 1
	}
	binary := (dst - src - x) & 0xff

	loBorrow := (dst & 0x0f) < (src&0x0f)+x
	t := int32(dst) - int32(src) - int32(x)
	hiBorrow := t < 0
	if loBorrow {
		t -= 6
	}
	if hiBorrow {
		t -= 0x60
	}
	res := uint32(t) & 0xff

	borrow := t < 0
	c.FlagC, c.FlagX = borrow, borrow
	c.FlagV = binary&^res&0x80 != 0
	c.FlagN = res&0x80 != 0
	if res != 0 {
		c.FlagZ = false
	}
	return res
}

// testCond evaluates one of the 16 condition codes.
func (c *CPU) testCond(cond uint16) bool {
	switch cond {
	case 0:
		return true
	case 1:
		return false
	case 2: // HI
		return !c.FlagC && !c.FlagZ
	case 3: // LS
		return c.FlagC || c.FlagZ
	case 4: // CC / HS
		return !c.FlagC
	case 5: // CS / LO
		return c.FlagC
	case 6: // NE
		return !c.FlagZ
	case 7: // EQ
		return c.FlagZ
	case 8: // VC
		return !c.FlagV
	case 9: // VS
		return c.FlagV
	case 10: // PL
		return !c.FlagN
	case 11: // MI
		return c.FlagN
	case 12: // GE
		return c.FlagN == c.FlagV
	case 13: // LT
		return c.FlagN != c.FlagV
	case 14: // GT
		return !c.FlagZ && (c.FlagN == c.FlagV)
	default: // LE
		return c.FlagZ || (c.FlagN != c.FlagV)
	}
}
