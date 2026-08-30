package z80

// alu applies one of ADD/ADC/SUB/SBC/AND/XOR/OR/CP to the accumulator.
func (c *CPU) alu(kind uint8, v uint8) {
	switch kind {
	case 0:
		c.add8(v, 0)
	case 1:
		c.add8(v, c.F&FlagC)
	case 2:
		c.sub8(v, 0)
	case 3:
		c.sub8(v, c.F&FlagC)
	case 4:
		r := c.A & v
		c.A = r
		c.setFlags(sz53pTable[r] | FlagH)
	case 5:
		r := c.A ^ v
		c.A = r
		c.setFlags(sz53pTable[r])
	case 6:
		r := c.A | v
		c.A = r
		c.setFlags(sz53pTable[r])
	case 7: // CP - the undocumented bits come from the operand
		a := c.A
		r := uint16(a) - uint16(v)
		f := uint8(FlagN) | v&Flag53
		if uint8(r) == 0 {
			f |= FlagZ
		}
		f |= uint8(r) & FlagS
		if r&0x100 != 0 {
			f |= FlagC
		}
		if (a^v^uint8(r))&FlagH != 0 {
			f |= FlagH
		}
		if (a^v)&(a^uint8(r))&0x80 != 0 {
			f |= FlagPV
		}
		c.setFlags(f)
	}
}

func (c *CPU) add8(v, carry uint8) {
	a := c.A
	r := uint16(a) + uint16(v) + uint16(carry)
	res := uint8(r)
	f := sz53Table[res]
	if r&0x100 != 0 {
		f |= FlagC
	}
	if (a^v^res)&FlagH != 0 {
		f |= FlagH
	}
	if (a^res)&(v^res)&0x80 != 0 {
		f |= FlagPV
	}
	c.A = res
	c.setFlags(f)
}

func (c *CPU) sub8(v, carry uint8) {
	a := c.A
	r := uint16(a) - uint16(v) - uint16(carry)
	res := uint8(r)
	f := sz53Table[res] | FlagN
	if r&0x100 != 0 {
		f |= FlagC
	}
	if (a^v^res)&FlagH != 0 {
		f |= FlagH
	}
	if (a^v)&(a^res)&0x80 != 0 {
		f |= FlagPV
	}
	c.A = res
	c.setFlags(f)
}

// incDec implements INC r and DEC r, which leave carry alone.
func (c *CPU) incDec(v uint8, inc bool) uint8 {
	var res uint8
	f := c.F & FlagC
	if inc {
		res = v + 1
		if v&0x0f == 0x0f {
			f |= FlagH
		}
		if v == 0x7f {
			f |= FlagPV
		}
	} else {
		res = v - 1
		if v&0x0f == 0x00 {
			f |= FlagH
		}
		if v == 0x80 {
			f |= FlagPV
		}
		f |= FlagN
	}
	f |= sz53Table[res]
	c.setFlags(f)
	return res
}

// addWord is ADD HL,rp - it keeps S, Z and P/V.
func (c *CPU) addWord(p uint8, ix idxMode) {
	c.idle(7)
	hl := c.idxReg(ix)
	v := c.rp(p, ix)
	c.WZ = hl + 1
	r := uint32(hl) + uint32(v)
	res := uint16(r)
	f := c.F & (FlagS | FlagZ | FlagPV)
	f |= uint8(res>>8) & Flag53
	if r&0x10000 != 0 {
		f |= FlagC
	}
	if (hl^v^res)&0x1000 != 0 {
		f |= FlagH
	}
	c.setIdxReg(ix, res)
	c.setFlags(f)
}

func (c *CPU) adcWord(v uint16) {
	c.idle(7)
	hl := c.HL()
	c.WZ = hl + 1
	carry := uint32(c.F & FlagC)
	r := uint32(hl) + uint32(v) + carry
	res := uint16(r)
	var f uint8
	if res == 0 {
		f |= FlagZ
	}
	f |= uint8(res>>8) & (FlagS | Flag53)
	if r&0x10000 != 0 {
		f |= FlagC
	}
	if (hl^v^res)&0x1000 != 0 {
		f |= FlagH
	}
	if (hl^res)&(v^res)&0x8000 != 0 {
		f |= FlagPV
	}
	c.SetHL(res)
	c.setFlags(f)
}

func (c *CPU) sbcWord(v uint16) {
	c.idle(7)
	hl := c.HL()
	c.WZ = hl + 1
	carry := uint32(c.F & FlagC)
	r := uint32(hl) - uint32(v) - carry
	res := uint16(r)
	f := uint8(FlagN)
	if res == 0 {
		f |= FlagZ
	}
	f |= uint8(res>>8) & (FlagS | Flag53)
	if r&0x10000 != 0 {
		f |= FlagC
	}
	if (hl^v^res)&0x1000 != 0 {
		f |= FlagH
	}
	if (hl^v)&(hl^res)&0x8000 != 0 {
		f |= FlagPV
	}
	c.SetHL(res)
	c.setFlags(f)
}

// accumulatorOp covers RLCA through CCF.
func (c *CPU) accumulatorOp(y uint8) {
	switch y {
	case 0: // RLCA
		carry := c.A >> 7
		c.A = c.A<<1 | carry
		c.setFlags(c.F&(FlagS|FlagZ|FlagPV) | c.A&Flag53 | carry)
	case 1: // RRCA
		carry := c.A & 1
		c.A = c.A>>1 | carry<<7
		c.setFlags(c.F&(FlagS|FlagZ|FlagPV) | c.A&Flag53 | carry)
	case 2: // RLA
		carry := c.A >> 7
		c.A = c.A<<1 | c.F&FlagC
		c.setFlags(c.F&(FlagS|FlagZ|FlagPV) | c.A&Flag53 | carry)
	case 3: // RRA
		carry := c.A & 1
		c.A = c.A>>1 | (c.F&FlagC)<<7
		c.setFlags(c.F&(FlagS|FlagZ|FlagPV) | c.A&Flag53 | carry)
	case 4: // DAA
		c.daa()
	case 5: // CPL
		c.A = ^c.A
		c.setFlags(c.F&(FlagS|FlagZ|FlagPV|FlagC) | FlagH | FlagN | c.A&Flag53)
	case 6: // SCF
		f := c.F&(FlagS|FlagZ|FlagPV) | FlagC
		f |= ((c.prevQ ^ c.F) | c.A) & Flag53
		c.setFlags(f)
	case 7: // CCF
		f := c.F & (FlagS | FlagZ | FlagPV)
		if c.F&FlagC != 0 {
			f |= FlagH
		} else {
			f |= FlagC
		}
		f |= ((c.prevQ ^ c.F) | c.A) & Flag53
		c.setFlags(f)
	}
}

func (c *CPU) daa() {
	a := c.A
	var correction uint8
	carry := c.F&FlagC != 0

	if c.F&FlagH != 0 || a&0x0f > 9 {
		correction |= 0x06
	}
	if carry || a > 0x99 {
		correction |= 0x60
		carry = true
	}

	var res uint8
	var half uint8
	if c.F&FlagN != 0 {
		res = a - correction
		if c.F&FlagH != 0 && a&0x0f < 6 {
			half = FlagH
		}
	} else {
		res = a + correction
		if a&0x0f > 9 {
			half = FlagH
		}
	}

	f := sz53pTable[res] | c.F&FlagN | half
	if carry {
		f |= FlagC
	}
	c.A = res
	c.setFlags(f)
}

// --- CB prefix ------------------------------------------------------------

// rotate implements the eight CB shift/rotate operations.
func (c *CPU) rotate(kind uint8, v uint8) uint8 {
	var res, carry uint8
	switch kind {
	case 0: // RLC
		carry = v >> 7
		res = v<<1 | carry
	case 1: // RRC
		carry = v & 1
		res = v>>1 | carry<<7
	case 2: // RL
		carry = v >> 7
		res = v<<1 | c.F&FlagC
	case 3: // RR
		carry = v & 1
		res = v>>1 | (c.F&FlagC)<<7
	case 4: // SLA
		carry = v >> 7
		res = v << 1
	case 5: // SRA
		carry = v & 1
		res = v>>1 | v&0x80
	case 6: // SLL - undocumented, shifts in a one
		carry = v >> 7
		res = v<<1 | 1
	case 7: // SRL
		carry = v & 1
		res = v >> 1
	}
	c.setFlags(sz53pTable[res] | carry)
	return res
}

func (c *CPU) bitTest(bit uint8, v uint8, undoc uint8) {
	f := c.F&FlagC | FlagH
	if v&(1<<bit) == 0 {
		f |= FlagZ | FlagPV
	} else if bit == 7 {
		f |= FlagS
	}
	f |= undoc & Flag53
	c.setFlags(f)
}

func (c *CPU) execCB() {
	op := c.fetch()
	x := op >> 6
	y := (op >> 3) & 7
	z := op & 7

	if z == 6 {
		a := c.HL()
		v := c.read(a)
		if x == 1 { // BIT n,(HL) - undocumented bits come from WZ
			c.idle(1)
			c.bitTest(y, v, uint8(c.WZ>>8))
			return
		}
		c.idle(1)
		c.write(a, c.cbApply(x, y, v))
		return
	}

	v := c.reg(z, idxHL)
	if x == 1 {
		c.bitTest(y, v, v)
		return
	}
	c.setReg(z, idxHL, c.cbApply(x, y, v))
}

func (c *CPU) cbApply(x, y, v uint8) uint8 {
	switch x {
	case 0:
		return c.rotate(y, v)
	case 2:
		return v &^ (1 << y)
	default:
		return v | 1<<y
	}
}

// execIndexCB handles the DD CB d op / FD CB d op group, where the result is
// also copied into the named register unless that field selects (HL).
func (c *CPU) execIndexCB(ix idxMode) {
	d := int8(c.imm8())
	op := c.fetchNoR()
	c.idle(2)

	a := uint16(int32(c.idxReg(ix)) + int32(d))
	c.WZ = a

	x := op >> 6
	y := (op >> 3) & 7
	z := op & 7

	v := c.read(a)
	if x == 1 { // BIT n,(IX+d)
		c.idle(1)
		c.bitTest(y, v, uint8(a>>8))
		return
	}
	res := c.cbApply(x, y, v)
	c.idle(1)
	c.write(a, res)
	if z != 6 {
		c.setReg(z, idxHL, res)
	}
}

// --- ED prefix ------------------------------------------------------------

func (c *CPU) execED() {
	op := c.fetch()
	x := op >> 6
	y := (op >> 3) & 7
	z := op & 7
	p := y >> 1
	q := y & 1

	switch x {
	case 1:
		switch z {
		case 0: // IN r,(C)
			v := c.in(c.BC())
			c.WZ = c.BC() + 1
			if y != 6 {
				c.setReg(y, idxHL, v)
			}
			c.setFlags(sz53pTable[v] | c.F&FlagC)
		case 1: // OUT (C),r
			var v uint8
			if y != 6 {
				v = c.reg(y, idxHL)
			}
			c.out(c.BC(), v)
			c.WZ = c.BC() + 1
		case 2:
			if q == 0 {
				c.sbcWord(c.rp(p, idxHL))
			} else {
				c.adcWord(c.rp(p, idxHL))
			}
		case 3:
			nn := c.imm16()
			c.WZ = nn + 1
			if q == 0 { // LD (nn),rp
				v := c.rp(p, idxHL)
				c.write(nn, uint8(v))
				c.write(nn+1, uint8(v>>8))
			} else { // LD rp,(nn)
				lo := uint16(c.read(nn))
				hi := uint16(c.read(nn + 1))
				c.setRp(p, idxHL, hi<<8|lo)
			}
		case 4: // NEG
			v := c.A
			c.A = 0
			c.sub8(v, 0)
		case 5: // RETN / RETI
			c.IFF1 = c.IFF2
			c.PC = c.pop()
			c.WZ = c.PC
		case 6: // IM
			switch y {
			case 0, 1, 4, 5:
				c.IM = 0
			case 2, 6:
				c.IM = 1
			default:
				c.IM = 2
			}
		case 7:
			switch y {
			case 0: // LD I,A
				c.idle(1)
				c.I = c.A
			case 1: // LD R,A
				c.idle(1)
				c.R = c.A
			case 2: // LD A,I
				c.idle(1)
				c.A = c.I
				c.ldAIR()
			case 3: // LD A,R
				c.idle(1)
				c.A = c.R
				c.ldAIR()
			case 4: // RRD
				c.rrd()
			case 5: // RLD
				c.rld()
			}
		}

	case 2:
		if z <= 3 && y >= 4 {
			c.blockOp(y, z)
		}
		// Everything else in this block behaves as two NOPs.
	}
}

func (c *CPU) ldAIR() {
	f := sz53Table[c.A] | c.F&FlagC
	if c.IFF2 {
		f |= FlagPV
	}
	c.setFlags(f)
}

func (c *CPU) rrd() {
	a := c.HL()
	v := c.read(a)
	c.idle(4)
	c.write(a, c.A<<4|v>>4)
	c.A = c.A&0xf0 | v&0x0f
	c.WZ = a + 1
	c.setFlags(sz53pTable[c.A] | c.F&FlagC)
}

func (c *CPU) rld() {
	a := c.HL()
	v := c.read(a)
	c.idle(4)
	c.write(a, v<<4|c.A&0x0f)
	c.A = c.A&0xf0 | v>>4
	c.WZ = a + 1
	c.setFlags(sz53pTable[c.A] | c.F&FlagC)
}

// blockOp implements LDI/LDD/LDIR/LDDR, CPI/CPD/CPIR/CPDR, INI/IND/INIR/INDR
// and OUTI/OUTD/OTIR/OTDR, including the undocumented flag behaviour of the
// repeating forms.
func (c *CPU) blockOp(y, z uint8) {
	inc := y&1 == 0 // y is 4 or 6 for the incrementing forms
	repeat := y >= 6

	switch z {
	case 0: // LDI / LDD / LDIR / LDDR
		v := c.read(c.HL())
		c.write(c.DE(), v)
		c.idle(2)
		if inc {
			c.SetHL(c.HL() + 1)
			c.SetDE(c.DE() + 1)
		} else {
			c.SetHL(c.HL() - 1)
			c.SetDE(c.DE() - 1)
		}
		c.SetBC(c.BC() - 1)

		n := c.A + v
		f := c.F & (FlagS | FlagZ | FlagC)
		f |= n & Flag3
		if n&0x02 != 0 {
			f |= Flag5
		}
		if c.BC() != 0 {
			f |= FlagPV
		}

		if repeat && c.BC() != 0 {
			c.idle(5)
			c.PC -= 2
			c.WZ = c.PC + 1
			f = f&^Flag53 | uint8(c.PC>>8)&Flag53
		}
		c.setFlags(f)

	case 1: // CPI / CPD / CPIR / CPDR
		v := c.read(c.HL())
		c.idle(5)
		res := c.A - v
		half := (c.A ^ v ^ res) & FlagH
		if inc {
			c.SetHL(c.HL() + 1)
			c.WZ++
		} else {
			c.SetHL(c.HL() - 1)
			c.WZ--
		}
		c.SetBC(c.BC() - 1)

		f := c.F&FlagC | FlagN | half
		f |= res & FlagS
		if res == 0 {
			f |= FlagZ
		}
		n := res
		if half != 0 {
			n--
		}
		f |= n & Flag3
		if n&0x02 != 0 {
			f |= Flag5
		}
		if c.BC() != 0 {
			f |= FlagPV
		}

		if repeat && c.BC() != 0 && res != 0 {
			c.idle(5)
			c.PC -= 2
			c.WZ = c.PC + 1
			f = f&^Flag53 | uint8(c.PC>>8)&Flag53
		}
		c.setFlags(f)

	case 2: // INI / IND / INIR / INDR
		c.idle(1)
		v := c.in(c.BC())
		c.write(c.HL(), v)
		if inc {
			c.WZ = c.BC() + 1
			c.SetHL(c.HL() + 1)
		} else {
			c.WZ = c.BC() - 1
			c.SetHL(c.HL() - 1)
		}
		c.B--
		var k uint16
		if inc {
			k = uint16(v) + uint16(c.C+1)
		} else {
			k = uint16(v) + uint16(c.C-1)
		}
		f := c.blockIOFlags(v, k)
		if repeat && c.B != 0 {
			c.idle(5)
			c.PC -= 2
			c.WZ = c.PC + 1
			f = c.blockIORepeatFlags(f, v)
		}
		c.setFlags(f)

	default: // OUTI / OUTD / OTIR / OTDR
		c.idle(1)
		v := c.read(c.HL())
		c.B--
		c.out(c.BC(), v)
		if inc {
			c.SetHL(c.HL() + 1)
			c.WZ = c.BC() + 1
		} else {
			c.SetHL(c.HL() - 1)
			c.WZ = c.BC() - 1
		}
		f := c.blockIOFlags(v, uint16(v)+uint16(c.L))
		if repeat && c.B != 0 {
			c.idle(5)
			c.PC -= 2
			c.WZ = c.PC + 1
			f = c.blockIORepeatFlags(f, v)
		}
		c.setFlags(f)
	}
}

// blockIOFlags is the shared flag rule for the four I/O block instructions.
// k is the sum the hardware forms from the transferred byte and a pointer
// register, which drives half-carry, carry and parity.
func (c *CPU) blockIOFlags(v uint8, k uint16) uint8 {
	f := sz53Table[c.B]
	if v&0x80 != 0 {
		f |= FlagN
	}
	if k > 0xff {
		f |= FlagH | FlagC
	}
	f |= parityTable[uint8(k&7)^c.B]
	return f
}

// blockIORepeatFlags applies the extra adjustment the repeating I/O block
// instructions make on every iteration but the last.
func (c *CPU) blockIORepeatFlags(f, v uint8) uint8 {
	pf := f&FlagPV != 0
	hf := false
	if f&FlagC != 0 {
		if v&0x80 != 0 {
			pf = pf == (parityTable[(c.B-1)&7] != 0)
			hf = c.B&0x0f == 0x00
		} else {
			pf = pf == (parityTable[(c.B+1)&7] != 0)
			hf = c.B&0x0f == 0x0f
		}
	} else {
		pf = pf == (parityTable[c.B&7] != 0)
	}

	f &^= FlagPV | FlagH | Flag53
	if pf {
		f |= FlagPV
	}
	if hf {
		f |= FlagH
	}
	f |= uint8(c.PC>>8) & Flag53
	return f
}
