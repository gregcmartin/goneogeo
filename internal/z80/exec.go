package z80

// idxMode selects which register the (HL) / H / L operands refer to.
type idxMode int

const (
	idxHL idxMode = iota
	idxIX
	idxIY
)

func (c *CPU) idxReg(ix idxMode) uint16 {
	switch ix {
	case idxIX:
		return c.IX
	case idxIY:
		return c.IY
	}
	return c.HL()
}

func (c *CPU) setIdxReg(ix idxMode, v uint16) {
	switch ix {
	case idxIX:
		c.IX = v
	case idxIY:
		c.IY = v
	default:
		c.SetHL(v)
	}
}

// reg reads one of B,C,D,E,H,L,A honouring an index prefix. Index 6 is the
// memory operand and must be handled by the caller.
func (c *CPU) reg(y uint8, ix idxMode) uint8 {
	switch y {
	case 0:
		return c.B
	case 1:
		return c.C
	case 2:
		return c.D
	case 3:
		return c.E
	case 4:
		if ix != idxHL {
			return uint8(c.idxReg(ix) >> 8)
		}
		return c.H
	case 5:
		if ix != idxHL {
			return uint8(c.idxReg(ix))
		}
		return c.L
	case 7:
		return c.A
	}
	return 0
}

func (c *CPU) setReg(y uint8, ix idxMode, v uint8) {
	switch y {
	case 0:
		c.B = v
	case 1:
		c.C = v
	case 2:
		c.D = v
	case 3:
		c.E = v
	case 4:
		if ix != idxHL {
			c.setIdxReg(ix, uint16(v)<<8|c.idxReg(ix)&0xff)
		} else {
			c.H = v
		}
	case 5:
		if ix != idxHL {
			c.setIdxReg(ix, c.idxReg(ix)&0xff00|uint16(v))
		} else {
			c.L = v
		}
	case 7:
		c.A = v
	}
}

// rp reads a register pair from the BC,DE,HL,SP table.
func (c *CPU) rp(p uint8, ix idxMode) uint16 {
	switch p {
	case 0:
		return c.BC()
	case 1:
		return c.DE()
	case 2:
		return c.idxReg(ix)
	}
	return c.SP
}

func (c *CPU) setRp(p uint8, ix idxMode, v uint16) {
	switch p {
	case 0:
		c.SetBC(v)
	case 1:
		c.SetDE(v)
	case 2:
		c.setIdxReg(ix, v)
	default:
		c.SP = v
	}
}

// rp2 is the BC,DE,HL,AF table used by PUSH and POP.
func (c *CPU) rp2(p uint8, ix idxMode) uint16 {
	if p == 3 {
		return c.AF()
	}
	return c.rp(p, ix)
}

func (c *CPU) setRp2(p uint8, ix idxMode, v uint16) {
	if p == 3 {
		c.SetAF(v)
		return
	}
	c.setRp(p, ix, v)
}

func (c *CPU) cond(y uint8) bool {
	switch y {
	case 0:
		return c.F&FlagZ == 0
	case 1:
		return c.F&FlagZ != 0
	case 2:
		return c.F&FlagC == 0
	case 3:
		return c.F&FlagC != 0
	case 4:
		return c.F&FlagPV == 0
	case 5:
		return c.F&FlagPV != 0
	case 6:
		return c.F&FlagS == 0
	}
	return c.F&FlagS != 0
}

// memAddr resolves the (HL) operand, consuming the displacement byte and the
// address-calculation cycles for an index prefix.
func (c *CPU) memAddr(ix idxMode, extraIdle int64) uint16 {
	if ix == idxHL {
		return c.HL()
	}
	d := int8(c.imm8())
	c.idle(extraIdle)
	a := uint16(int32(c.idxReg(ix)) + int32(d))
	c.WZ = a
	return a
}

// execute decodes one instruction, absorbing any prefix bytes. Q is cleared
// up front and re-armed by setFlags, so it ends up holding F only for
// instructions that actually computed flags.
func (c *CPU) execute() {
	c.prevQ = c.Q
	c.Q = 0
	ix := idxHL
	for {
		op := c.fetch()
		switch op {
		case 0xdd:
			ix = idxIX
			c.prevQ = 0 // the prefix is its own M1 cycle and sets no flags
		case 0xfd:
			ix = idxIY
			c.prevQ = 0
		case 0xcb:
			if ix == idxHL {
				c.execCB()
			} else {
				c.execIndexCB(ix)
			}
			return
		case 0xed:
			c.execED()
			return
		default:
			c.execMain(op, ix)
			return
		}
	}
}

func (c *CPU) execMain(op uint8, ix idxMode) {
	x := op >> 6
	y := (op >> 3) & 7
	z := op & 7
	p := y >> 1
	q := y & 1

	switch x {
	case 0:
		switch z {
		case 0:
			switch {
			case y == 0: // NOP
			case y == 1: // EX AF,AF'
				c.A, c.A_ = c.A_, c.A
				c.F, c.F_ = c.F_, c.F
			case y == 2: // DJNZ d
				c.idle(1)
				d := int8(c.imm8())
				c.B--
				if c.B != 0 {
					c.idle(5)
					c.PC = uint16(int32(c.PC) + int32(d))
					c.WZ = c.PC
				}
			case y == 3: // JR d
				d := int8(c.imm8())
				c.idle(5)
				c.PC = uint16(int32(c.PC) + int32(d))
				c.WZ = c.PC
			default: // JR cc,d
				d := int8(c.imm8())
				if c.cond(y - 4) {
					c.idle(5)
					c.PC = uint16(int32(c.PC) + int32(d))
					c.WZ = c.PC
				}
			}
		case 1:
			if q == 0 { // LD rp,nn
				c.setRp(p, ix, c.imm16())
			} else { // ADD HL,rp
				c.addWord(p, ix)
			}
			if q == 0 {
			}
		case 2:
			c.loadIndirect(p, q, ix)
		case 3:
			c.idle(2)
			if q == 0 {
				c.setRp(p, ix, c.rp(p, ix)+1)
			} else {
				c.setRp(p, ix, c.rp(p, ix)-1)
			}
		case 4, 5: // INC/DEC r
			inc := z == 4
			if y == 6 {
				a := c.memAddr(ix, 5)
				v := c.read(a)
				c.idle(1)
				c.write(a, c.incDec(v, inc))
			} else {
				c.setReg(y, ix, c.incDec(c.reg(y, ix), inc))
			}
		case 6: // LD r,n
			if y == 6 {
				// The displacement precedes the immediate for (IX+d).
				var a uint16
				if ix == idxHL {
					a = c.HL()
				} else {
					d := int8(c.imm8())
					a = uint16(int32(c.idxReg(ix)) + int32(d))
					c.WZ = a
				}
				n := c.imm8()
				if ix != idxHL {
					c.idle(2)
				}
				c.write(a, n)
			} else {
				c.setReg(y, ix, c.imm8())
			}
		case 7:
			c.accumulatorOp(y)
		}

	case 1:
		if y == 6 && z == 6 { // HALT
			c.Halted = true
			return
		}
		switch {
		case y == 6: // LD (HL),r  - r is never an index half register
			a := c.memAddr(ix, 5)
			c.write(a, c.reg(z, idxHL))
		case z == 6: // LD r,(HL)
			a := c.memAddr(ix, 5)
			c.setReg(y, idxHL, c.read(a))
		default:
			c.setReg(y, ix, c.reg(z, ix))
		}

	case 2: // alu[y] r[z]
		var v uint8
		if z == 6 {
			v = c.read(c.memAddr(ix, 5))
		} else {
			v = c.reg(z, ix)
		}
		c.alu(y, v)

	case 3:
		switch z {
		case 0: // RET cc
			c.idle(1)
			if c.cond(y) {
				c.PC = c.pop()
				c.WZ = c.PC
			}
		case 1:
			if q == 0 { // POP rp2
				c.setRp2(p, ix, c.pop())
			} else {
				switch p {
				case 0: // RET
					c.PC = c.pop()
					c.WZ = c.PC
				case 1: // EXX
					c.B, c.B_ = c.B_, c.B
					c.C, c.C_ = c.C_, c.C
					c.D, c.D_ = c.D_, c.D
					c.E, c.E_ = c.E_, c.E
					c.H, c.H_ = c.H_, c.H
					c.L, c.L_ = c.L_, c.L
				case 2: // JP (HL)
					c.PC = c.idxReg(ix)
				case 3: // LD SP,HL
					c.idle(2)
					c.SP = c.idxReg(ix)
				}
			}
		case 2: // JP cc,nn
			nn := c.imm16()
			c.WZ = nn
			if c.cond(y) {
				c.PC = nn
			}
		case 3:
			switch y {
			case 0: // JP nn
				nn := c.imm16()
				c.PC = nn
				c.WZ = nn
			case 2: // OUT (n),A
				n := c.imm8()
				port := uint16(c.A)<<8 | uint16(n)
				c.out(port, c.A)
				c.WZ = uint16(c.A)<<8 | uint16(n+1)
			case 3: // IN A,(n)
				n := c.imm8()
				port := uint16(c.A)<<8 | uint16(n)
				c.A = c.in(port)
				c.WZ = port + 1
			case 4: // EX (SP),HL
				lo := uint16(c.read(c.SP))
				hi := uint16(c.read(c.SP + 1))
				c.idle(1)
				v := c.idxReg(ix)
				c.write(c.SP+1, uint8(v>>8))
				c.write(c.SP, uint8(v))
				c.idle(2)
				nv := hi<<8 | lo
				c.setIdxReg(ix, nv)
				c.WZ = nv
			case 5: // EX DE,HL - unaffected by an index prefix
				d, e := c.D, c.E
				c.D, c.E = c.H, c.L
				c.H, c.L = d, e
			case 6: // DI
				c.IFF1, c.IFF2 = false, false
			case 7: // EI
				c.IFF1, c.IFF2 = true, true
				c.EIPending = true
			}
		case 4: // CALL cc,nn
			nn := c.imm16()
			c.WZ = nn
			if c.cond(y) {
				c.idle(1)
				c.push(c.PC)
				c.PC = nn
			}
		case 5:
			if q == 0 { // PUSH rp2
				c.idle(1)
				c.push(c.rp2(p, ix))
			} else if p == 0 { // CALL nn
				nn := c.imm16()
				c.WZ = nn
				c.idle(1)
				c.push(c.PC)
				c.PC = nn
			}
		case 6: // alu[y] n
			c.alu(y, c.imm8())
		case 7: // RST
			c.idle(1)
			c.push(c.PC)
			c.PC = uint16(y) * 8
			c.WZ = c.PC
		}
	}
}

// loadIndirect covers the eight x=0,z=2 load forms.
func (c *CPU) loadIndirect(p, q uint8, ix idxMode) {
	switch {
	case q == 0 && p == 0: // LD (BC),A
		a := c.BC()
		c.write(a, c.A)
		c.WZ = uint16(c.A)<<8 | uint16(uint8(a)+1)
	case q == 0 && p == 1: // LD (DE),A
		a := c.DE()
		c.write(a, c.A)
		c.WZ = uint16(c.A)<<8 | uint16(uint8(a)+1)
	case q == 0 && p == 2: // LD (nn),HL
		nn := c.imm16()
		v := c.idxReg(ix)
		c.write(nn, uint8(v))
		c.write(nn+1, uint8(v>>8))
		c.WZ = nn + 1
	case q == 0 && p == 3: // LD (nn),A
		nn := c.imm16()
		c.write(nn, c.A)
		c.WZ = uint16(c.A)<<8 | uint16(uint8(nn)+1)
	case q == 1 && p == 0: // LD A,(BC)
		a := c.BC()
		c.A = c.read(a)
		c.WZ = a + 1
	case q == 1 && p == 1: // LD A,(DE)
		a := c.DE()
		c.A = c.read(a)
		c.WZ = a + 1
	case q == 1 && p == 2: // LD HL,(nn)
		nn := c.imm16()
		lo := uint16(c.read(nn))
		hi := uint16(c.read(nn + 1))
		c.setIdxReg(ix, hi<<8|lo)
		c.WZ = nn + 1
	default: // LD A,(nn)
		nn := c.imm16()
		c.A = c.read(nn)
		c.WZ = nn + 1
	}
}
