package m68k

func b2u(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func sizeBits(size int) uint32 {
	switch size {
	case Byte:
		return 8
	case Word:
		return 16
	default:
		return 32
	}
}

// --- illegal / unimplemented ---------------------------------------------

func opIllegal(c *CPU, op uint16) {
	c.PC -= 2
	c.Exception(VecIllegal)
}

func opLineA(c *CPU, op uint16) {
	c.PC -= 2
	c.Exception(VecLineA)
}

func opLineF(c *CPU, op uint16) {
	c.PC -= 2
	c.Exception(VecLineF)
}

// --- MOVE ----------------------------------------------------------------

func opMove(c *CPU, op uint16) {
	var size int
	switch op >> 12 {
	case 1:
		size = Byte
	case 3:
		size = Word
	default:
		size = Long
	}
	srcMode, srcReg := (op>>3)&7, op&7
	dstMode, dstReg := (op>>6)&7, (op>>9)&7

	src := c.eaLoad(c.eaDecode(srcMode, srcReg, size), size)

	if dstMode == 1 { // MOVEA - no flags, always sign extended to 32 bits
		if size == Word {
			c.A[dstReg] = uint32(int32(int16(uint16(src))))
		} else {
			c.A[dstReg] = src
		}
	} else if dstMode == 3 { // (An)+ : the pointer advances after the write
		c.setLogicFlags(src, size)
		n := sizeBytes[size]
		if dstReg == 7 && size == Byte {
			n = 2
		}
		c.writeSize(c.A[dstReg], size, src)
		c.A[dstReg] += n
	} else {
		c.setLogicFlags(src, size)
		c.eaStore(c.eaDecodeW(dstMode, dstReg, size), size, src)
	}
	c.Cycles += 4 + eaCost(srcMode, srcReg, size) + eaCost(dstMode, dstReg, size)
}

func opMoveq(c *CPU, op uint16) {
	v := uint32(int32(int8(uint8(op))))
	c.D[(op>>9)&7] = v
	c.setLogicFlags(v, Long)
	c.Cycles += 4
}

// --- immediate ALU group (ORI/ANDI/SUBI/ADDI/EORI/CMPI) -------------------

func immSize(op uint16) int { return int((op >> 6) & 3) }

func opImmALU(c *CPU, op uint16) {
	size := immSize(op)
	kind := (op >> 9) & 7
	mode, reg := (op>>3)&7, op&7

	var imm uint32
	switch size {
	case Byte:
		imm = uint32(c.fetch()) & 0xff
	case Word:
		imm = uint32(c.fetch())
	default:
		imm = c.fetch32()
	}

	e := c.eaDecode(mode, reg, size)
	dst := c.eaLoad(e, size)

	var res uint32
	switch kind {
	case 0: // ORI
		res = dst | imm
		c.setLogicFlags(res, size)
	case 1: // ANDI
		res = dst & imm
		c.setLogicFlags(res, size)
	case 2: // SUBI
		res = c.aluSub(imm, dst, size)
	case 3: // ADDI
		res = c.aluAdd(imm, dst, size)
	case 5: // EORI
		res = dst ^ imm
		c.setLogicFlags(res, size)
	case 6: // CMPI
		c.aluCmp(imm, dst, size)
		c.Cycles += 8 + eaCost(mode, reg, size)
		return
	}
	c.eaStore(e, size, res)
	base := int64(8)
	if size == Long {
		base = 16
	}
	if e.kind == eaDataReg {
		base = 8
		if size == Long {
			base = 16
		}
	}
	c.Cycles += base + eaCost(mode, reg, size)
}

// ORI/ANDI/EORI to CCR and to SR.
func opImmToCCR(c *CPU, op uint16) {
	kind := (op >> 9) & 7
	imm := uint32(c.fetch()) & 0xff
	ccr := uint32(c.CCR())
	switch kind {
	case 0:
		ccr |= imm
	case 1:
		ccr &= imm
	case 5:
		ccr ^= imm
	}
	c.SetCCR(uint16(ccr))
	c.Cycles += 20
}

func opImmToSR(c *CPU, op uint16) {
	if !c.checkPrivilege() {
		return
	}
	kind := (op >> 9) & 7
	imm := uint32(c.fetch())
	sr := uint32(c.SR())
	switch kind {
	case 0:
		sr |= imm
	case 1:
		sr &= imm
	case 5:
		sr ^= imm
	}
	c.SetSR(uint16(sr))
	c.Cycles += 20
}

// --- bit operations ------------------------------------------------------

// bitOp implements BTST/BCHG/BCLR/BSET for both static and dynamic forms.
func bitOp(c *CPU, op uint16, bit uint32) {
	kind := (op >> 6) & 3
	mode, reg := (op>>3)&7, op&7

	size := Byte
	if mode == 0 {
		size = Long
	}
	if size == Long {
		bit &= 31
	} else {
		bit &= 7
	}
	mask := uint32(1) << bit

	e := c.eaDecode(mode, reg, size)
	v := c.eaLoad(e, size)
	c.FlagZ = v&mask == 0

	switch kind {
	case 0: // BTST
		c.Cycles += 4 + eaCost(mode, reg, size)
		return
	case 1: // BCHG
		v ^= mask
	case 2: // BCLR
		v &^= mask
	case 3: // BSET
		v |= mask
	}
	c.eaStore(e, size, v)
	c.Cycles += 8 + eaCost(mode, reg, size)
}

func opBitStatic(c *CPU, op uint16) {
	bit := uint32(c.fetch())
	bitOp(c, op, bit)
	c.Cycles += 4
}

func opBitDynamic(c *CPU, op uint16) {
	bit := c.D[(op>>9)&7]
	bitOp(c, op, bit)
}

// --- MOVEP ---------------------------------------------------------------

func opMovep(c *CPU, op uint16) {
	dn := (op >> 9) & 7
	an := op & 7
	opmode := (op >> 6) & 7
	disp := uint32(int32(int16(c.fetch())))
	addr := c.A[an] + disp

	switch opmode {
	case 4: // word, memory to register
		v := c.read8(addr)<<8 | c.read8(addr+2)
		c.D[dn] = c.D[dn]&0xffff0000 | v&0xffff
		c.Cycles += 16
	case 5: // long, memory to register
		v := c.read8(addr)<<24 | c.read8(addr+2)<<16 | c.read8(addr+4)<<8 | c.read8(addr+6)
		c.D[dn] = v
		c.Cycles += 24
	case 6: // word, register to memory
		v := c.D[dn]
		c.write8(addr, v>>8)
		c.write8(addr+2, v)
		c.Cycles += 16
	default: // long, register to memory
		v := c.D[dn]
		c.write8(addr, v>>24)
		c.write8(addr+2, v>>16)
		c.write8(addr+4, v>>8)
		c.write8(addr+6, v)
		c.Cycles += 24
	}
}

// --- line 4 miscellaneous -------------------------------------------------

func opNegx(c *CPU, op uint16) {
	size := int((op >> 6) & 3)
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, size)
	v := c.eaLoad(e, size)
	c.eaStore(e, size, c.aluSubX(v, 0, size))
	c.Cycles += 4 + eaCost(mode, reg, size)
}

func opClr(c *CPU, op uint16) {
	size := int((op >> 6) & 3)
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, size)
	// The 68000 performs a (discarded) read before the write.
	c.eaLoad(e, size)
	c.eaStore(e, size, 0)
	c.FlagN, c.FlagV, c.FlagC = false, false, false
	c.FlagZ = true
	c.Cycles += 4 + eaCost(mode, reg, size)
}

func opNeg(c *CPU, op uint16) {
	size := int((op >> 6) & 3)
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, size)
	v := c.eaLoad(e, size)
	c.eaStore(e, size, c.aluSub(v, 0, size))
	c.Cycles += 4 + eaCost(mode, reg, size)
}

func opNot(c *CPU, op uint16) {
	size := int((op >> 6) & 3)
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, size)
	v := ^c.eaLoad(e, size)
	c.eaStore(e, size, v)
	c.setLogicFlags(v, size)
	c.Cycles += 4 + eaCost(mode, reg, size)
}

func opMoveFromSR(c *CPU, op uint16) {
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, Word)
	c.eaLoad(e, Word) // the 68000 reads the destination before writing it
	c.eaStore(e, Word, uint32(c.SR()))
	c.Cycles += 6 + eaCost(mode, reg, Word)
}

func opMoveToCCR(c *CPU, op uint16) {
	mode, reg := (op>>3)&7, op&7
	v := c.eaLoad(c.eaDecode(mode, reg, Word), Word)
	c.SetCCR(uint16(v))
	c.Cycles += 12 + eaCost(mode, reg, Word)
}

func opMoveToSR(c *CPU, op uint16) {
	if !c.checkPrivilege() {
		return
	}
	mode, reg := (op>>3)&7, op&7
	v := c.eaLoad(c.eaDecode(mode, reg, Word), Word)
	c.SetSR(uint16(v))
	c.Cycles += 12 + eaCost(mode, reg, Word)
}

func opNbcd(c *CPU, op uint16) {
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, Byte)
	dst := c.eaLoad(e, Byte)
	c.eaStore(e, Byte, c.sbcd(dst, 0))
	c.Cycles += 6 + eaCost(mode, reg, Byte)
}

func opSwap(c *CPU, op uint16) {
	reg := op & 7
	v := c.D[reg]
	v = v>>16 | v<<16
	c.D[reg] = v
	c.setLogicFlags(v, Long)
	c.Cycles += 4
}

func opPea(c *CPU, op uint16) {
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, Long)
	c.push32(e.addr)
	c.Cycles += 12 + eaCost(mode, reg, Long)
}

func opExt(c *CPU, op uint16) {
	reg := op & 7
	if (op>>6)&7 == 2 { // byte to word
		v := uint32(int32(int8(uint8(c.D[reg]))))
		c.D[reg] = c.D[reg]&0xffff0000 | v&0xffff
		c.setLogicFlags(v, Word)
	} else { // word to long
		v := uint32(int32(int16(uint16(c.D[reg]))))
		c.D[reg] = v
		c.setLogicFlags(v, Long)
	}
	c.Cycles += 4
}

func opMovem(c *CPU, op uint16) {
	dr := op&0x0400 != 0 // 1 = memory to register
	size := Word
	if op&0x0040 != 0 {
		size = Long
	}
	n := sizeBytes[size]
	mask := uint32(c.fetch())
	mode, reg := (op>>3)&7, op&7
	count := int64(0)

	regVal := func(i int) uint32 {
		if i < 8 {
			return c.D[i]
		}
		return c.A[i-8]
	}
	setReg := func(i int, v uint32) {
		if size == Word {
			v = uint32(int32(int16(uint16(v))))
		}
		if i < 8 {
			c.D[i] = v
		} else {
			c.A[i-8] = v
		}
	}

	switch {
	case !dr && mode == 4: // registers to -(An), reversed mask order
		// MOVEM commits the final pointer once, not per transfer.
		addr := c.A[reg]
		for i := 0; i < 16; i++ {
			if mask&(1<<uint(i)) != 0 {
				addr -= n
				c.writeSize(addr, size, regVal(15-i))
				count++
			}
		}
		c.A[reg] = addr
	case dr && mode == 3: // (An)+ to registers
		addr := c.A[reg]
		for i := 0; i < 16; i++ {
			if mask&(1<<uint(i)) != 0 {
				// The pointer advances before the transfer, which is
				// visible if the transfer faults.
				c.A[reg] = addr + n
				setReg(i, c.readSize(addr, size))
				addr += n
				count++
			}
		}
		c.A[reg] = addr
	default:
		e := c.eaDecode(mode, reg, size)
		addr := e.addr
		for i := 0; i < 16; i++ {
			if mask&(1<<uint(i)) != 0 {
				if dr {
					setReg(i, c.readSize(addr, size))
				} else {
					c.writeSize(addr, size, regVal(i))
				}
				addr += n
				count++
			}
		}
	}

	per := int64(4)
	if size == Long {
		per = 8
	}
	c.Cycles += 12 + count*per + eaCost(mode, reg, size)
}

func opTst(c *CPU, op uint16) {
	size := int((op >> 6) & 3)
	mode, reg := (op>>3)&7, op&7
	v := c.eaLoad(c.eaDecode(mode, reg, size), size)
	c.setLogicFlags(v, size)
	c.Cycles += 4 + eaCost(mode, reg, size)
}

func opTas(c *CPU, op uint16) {
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, Byte)
	v := c.eaLoad(e, Byte)
	c.setLogicFlags(v, Byte)
	c.eaStore(e, Byte, v|0x80)
	c.Cycles += 4 + eaCost(mode, reg, Byte)
}

func opTrap(c *CPU, op uint16) {
	c.Exception(VecTrapBase + int(op&0xf))
}

func opLink(c *CPU, op uint16) {
	reg := op & 7
	disp := uint32(int32(int16(c.fetch())))
	c.A[7] -= 4
	c.write32(c.A[7], c.A[reg])
	c.A[reg] = c.A[7]
	c.A[7] += disp
	c.Cycles += 16
}

func opUnlk(c *CPU, op uint16) {
	reg := op & 7
	c.A[7] = c.A[reg]
	c.A[reg] = c.pop32()
	c.Cycles += 12
}

func opMoveUSP(c *CPU, op uint16) {
	if !c.checkPrivilege() {
		return
	}
	reg := op & 7
	if op&8 != 0 { // USP to An
		c.A[reg] = c.USP
	} else {
		c.USP = c.A[reg]
	}
	c.Cycles += 4
}

func opReset(c *CPU, op uint16) {
	if !c.checkPrivilege() {
		return
	}
	if c.ResetOut != nil {
		c.ResetOut()
	}
	c.Cycles += 132
}

func opNop(c *CPU, op uint16) { c.Cycles += 4 }

func opStop(c *CPU, op uint16) {
	if !c.checkPrivilege() {
		return
	}
	sr := c.fetch()
	c.SetSR(sr)
	c.Stopped = true
	c.Cycles += 4
}

func opRte(c *CPU, op uint16) {
	if !c.checkPrivilege() {
		return
	}
	sr := c.pop16()
	pc := c.pop32()
	c.SetSR(uint16(sr))
	c.Cycles += 20
	c.setPC(pc)
}

func opRts(c *CPU, op uint16) {
	pc := c.pop32()
	c.Cycles += 16
	c.setPC(pc)
}

func opTrapv(c *CPU, op uint16) {
	if c.FlagV {
		c.Exception(VecTrapV)
		return
	}
	c.Cycles += 4
}

func opRtr(c *CPU, op uint16) {
	ccr := c.pop16()
	c.SetCCR(uint16(ccr))
	pc := c.pop32()
	c.Cycles += 20
	c.setPC(pc)
}

func opJsr(c *CPU, op uint16) {
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, Long)
	c.Cycles += 12 + eaCost(mode, reg, Long)
	ret := c.PC
	c.setPC(e.addr) // a misaligned target faults before anything is stacked
	c.push32(ret)
}

func opJmp(c *CPU, op uint16) {
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, Long)
	c.Cycles += 4 + eaCost(mode, reg, Long)
	c.setPC(e.addr)
}

func opLea(c *CPU, op uint16) {
	mode, reg := (op>>3)&7, op&7
	an := (op >> 9) & 7
	e := c.eaDecode(mode, reg, Long)
	c.A[an] = e.addr
	c.Cycles += 4 + eaCost(mode, reg, Long)
}

func opChk(c *CPU, op uint16) {
	dn := (op >> 9) & 7
	mode, reg := (op>>3)&7, op&7
	bound := int32(int16(uint16(c.eaLoad(c.eaDecode(mode, reg, Word), Word))))
	v := int32(int16(uint16(c.D[dn])))
	c.Cycles += 10 + eaCost(mode, reg, Word)
	// Undocumented but consistent on real hardware.
	c.FlagZ = uint16(c.D[dn]) == 0
	c.FlagV = false
	c.FlagC = false
	if v < 0 {
		c.FlagN = true
		c.Exception(VecChk)
		return
	}
	if v > bound {
		c.FlagN = false
		c.Exception(VecChk)
	}
}

// --- line 5: ADDQ/SUBQ/Scc/DBcc ------------------------------------------

func opAddqSubq(c *CPU, op uint16) {
	data := uint32((op >> 9) & 7)
	if data == 0 {
		data = 8
	}
	size := int((op >> 6) & 3)
	mode, reg := (op>>3)&7, op&7
	sub := op&0x0100 != 0

	if mode == 1 { // An destination: full 32-bit, no flags
		if sub {
			c.A[reg] -= data
		} else {
			c.A[reg] += data
		}
		c.Cycles += 8
		return
	}

	e := c.eaDecode(mode, reg, size)
	dst := c.eaLoad(e, size)
	var res uint32
	if sub {
		res = c.aluSub(data, dst, size)
	} else {
		res = c.aluAdd(data, dst, size)
	}
	c.eaStore(e, size, res)
	c.Cycles += 4 + eaCost(mode, reg, size)
}

func opScc(c *CPU, op uint16) {
	cond := (op >> 8) & 0xf
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, Byte)
	if c.testCond(cond) {
		c.eaStore(e, Byte, 0xff)
		c.Cycles += 6
	} else {
		c.eaStore(e, Byte, 0x00)
		c.Cycles += 4
	}
	c.Cycles += eaCost(mode, reg, Byte)
}

func opDbcc(c *CPU, op uint16) {
	cond := (op >> 8) & 0xf
	reg := op & 7
	base := c.PC
	disp := uint32(int32(int16(c.fetch())))
	if c.testCond(cond) {
		c.Cycles += 12
		return
	}
	v := (c.D[reg] - 1) & 0xffff
	c.D[reg] = c.D[reg]&0xffff0000 | v
	if v != 0xffff {
		c.Cycles += 10
		c.setPC(base + disp)
		return
	}
	c.Cycles += 14
}

// --- line 6: Bcc/BSR/BRA -------------------------------------------------

func opBranch(c *CPU, op uint16) {
	cond := (op >> 8) & 0xf
	disp := int32(int8(uint8(op)))
	base := c.PC
	if disp == 0 {
		disp = int32(int16(c.fetch()))
	}
	switch {
	case cond == 1: // BSR
		c.push32(c.PC)
		c.Cycles += 18
		c.setPC(base + uint32(disp))
	case cond == 0 || c.testCond(cond): // BRA or taken Bcc
		c.Cycles += 10
		c.setPC(base + uint32(disp))
	default:
		if uint8(op) == 0 {
			c.Cycles += 12
		} else {
			c.Cycles += 8
		}
	}
}

// --- lines 8/9/B/C/D: the register-form ALU ops --------------------------

// aluReg handles the "<ea> op Dn" and "Dn op <ea>" forms shared by
// OR, SUB, AND, ADD and EOR.
func aluReg(c *CPU, op uint16, kind int) {
	dn := (op >> 9) & 7
	opmode := (op >> 6) & 7
	size := int(opmode & 3)
	mode, reg := (op>>3)&7, op&7
	toEA := opmode&4 != 0

	if toEA {
		e := c.eaDecode(mode, reg, size)
		dst := c.eaLoad(e, size)
		src := maskSize(c.D[dn], size)
		var res uint32
		switch kind {
		case aluOr:
			res = dst | src
			c.setLogicFlags(res, size)
		case aluAnd:
			res = dst & src
			c.setLogicFlags(res, size)
		case aluEor:
			res = dst ^ src
			c.setLogicFlags(res, size)
		case aluSubK:
			res = c.aluSub(src, dst, size)
		case aluAddK:
			res = c.aluAdd(src, dst, size)
		}
		c.eaStore(e, size, res)
		base := int64(8)
		if size == Long {
			base = 12
		}
		c.Cycles += base + eaCost(mode, reg, size)
		return
	}

	src := c.eaLoad(c.eaDecode(mode, reg, size), size)
	dst := maskSize(c.D[dn], size)
	var res uint32
	switch kind {
	case aluOr:
		res = dst | src
		c.setLogicFlags(res, size)
	case aluAnd:
		res = dst & src
		c.setLogicFlags(res, size)
	case aluEor:
		res = dst ^ src
		c.setLogicFlags(res, size)
	case aluSubK:
		res = c.aluSub(src, dst, size)
	case aluAddK:
		res = c.aluAdd(src, dst, size)
	}
	c.D[dn] = insertSize(c.D[dn], size, res)
	base := int64(4)
	if size == Long {
		base = 6
	}
	c.Cycles += base + eaCost(mode, reg, size)
}

const (
	aluOr = iota
	aluAnd
	aluEor
	aluSubK
	aluAddK
)

func opOr(c *CPU, op uint16)  { aluReg(c, op, aluOr) }
func opAnd(c *CPU, op uint16) { aluReg(c, op, aluAnd) }
func opSub(c *CPU, op uint16) { aluReg(c, op, aluSubK) }
func opAdd(c *CPU, op uint16) { aluReg(c, op, aluAddK) }

func opEor(c *CPU, op uint16) {
	dn := (op >> 9) & 7
	size := int((op >> 6) & 3)
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, size)
	res := c.eaLoad(e, size) ^ maskSize(c.D[dn], size)
	c.setLogicFlags(res, size)
	c.eaStore(e, size, res)
	base := int64(8)
	if size == Long {
		base = 12
	}
	c.Cycles += base + eaCost(mode, reg, size)
}

func opCmp(c *CPU, op uint16) {
	dn := (op >> 9) & 7
	size := int((op >> 6) & 3)
	mode, reg := (op>>3)&7, op&7
	src := c.eaLoad(c.eaDecode(mode, reg, size), size)
	c.aluCmp(src, maskSize(c.D[dn], size), size)
	base := int64(4)
	if size == Long {
		base = 6
	}
	c.Cycles += base + eaCost(mode, reg, size)
}

func opCmpa(c *CPU, op uint16) {
	an := (op >> 9) & 7
	size := Word
	if op&0x0100 != 0 {
		size = Long
	}
	mode, reg := (op>>3)&7, op&7
	src := uint32(signExtend(c.eaLoad(c.eaDecode(mode, reg, size), size), size))
	c.aluCmp(src, c.A[an], Long)
	c.Cycles += 6 + eaCost(mode, reg, size)
}

func opCmpm(c *CPU, op uint16) {
	size := int((op >> 6) & 3)
	ax := (op >> 9) & 7
	ay := op & 7
	postInc := func(reg uint16) uint32 {
		addr := c.A[reg]
		n := sizeBytes[size]
		if size == Byte && reg == 7 {
			n = 2
		}
		c.A[reg] = addr + n
		return addr
	}
	src := c.readSize(postInc(ay), size)
	dst := c.readSize(postInc(ax), size)
	c.aluCmp(src, dst, size)
	if size == Long {
		c.Cycles += 20
	} else {
		c.Cycles += 12
	}
}

func opAdda(c *CPU, op uint16) {
	an := (op >> 9) & 7
	size := Word
	if op&0x0100 != 0 {
		size = Long
	}
	mode, reg := (op>>3)&7, op&7
	src := uint32(signExtend(c.eaLoad(c.eaDecode(mode, reg, size), size), size))
	c.A[an] += src
	c.Cycles += 8 + eaCost(mode, reg, size)
}

func opSuba(c *CPU, op uint16) {
	an := (op >> 9) & 7
	size := Word
	if op&0x0100 != 0 {
		size = Long
	}
	mode, reg := (op>>3)&7, op&7
	src := uint32(signExtend(c.eaLoad(c.eaDecode(mode, reg, size), size), size))
	c.A[an] -= src
	c.Cycles += 8 + eaCost(mode, reg, size)
}

// addx/subx share the register/predecrement operand shape.
func xOp(c *CPU, op uint16, add bool) {
	size := int((op >> 6) & 3)
	rx := (op >> 9) & 7
	ry := op & 7
	if op&8 != 0 { // -(Ay), -(Ax)
		src := c.readSize(c.preDecSplit(ry, size, true), size)
		dst := c.readSize(c.preDecSplit(rx, size, true), size)
		var res uint32
		if add {
			res = c.aluAddX(src, dst, size)
		} else {
			res = c.aluSubX(src, dst, size)
		}
		c.writeSize(c.A[rx], size, res)
		if size == Long {
			c.Cycles += 30
		} else {
			c.Cycles += 18
		}
		return
	}
	src := maskSize(c.D[ry], size)
	dst := maskSize(c.D[rx], size)
	var res uint32
	if add {
		res = c.aluAddX(src, dst, size)
	} else {
		res = c.aluSubX(src, dst, size)
	}
	c.D[rx] = insertSize(c.D[rx], size, res)
	if size == Long {
		c.Cycles += 8
	} else {
		c.Cycles += 4
	}
}

func opAddx(c *CPU, op uint16) { xOp(c, op, true) }
func opSubx(c *CPU, op uint16) { xOp(c, op, false) }

// bcdOp shares the operand shape with ADDX/SUBX but is byte-only.
func bcdOp(c *CPU, op uint16, add bool) {
	rx := (op >> 9) & 7
	ry := op & 7
	var src, dst uint32
	var e ea
	if op&8 != 0 {
		src = c.read8(c.preDec(ry, Byte))
		dst = c.read8(c.preDec(rx, Byte))
		e = ea{kind: eaMem, addr: c.A[rx]}
		c.Cycles += 18
	} else {
		src = c.D[ry] & 0xff
		dst = c.D[rx] & 0xff
		e = ea{kind: eaDataReg, reg: int(rx)}
		c.Cycles += 6
	}
	var res uint32
	if add {
		res = c.abcd(src, dst)
	} else {
		res = c.sbcd(src, dst)
	}
	c.eaStore(e, Byte, res)
}

func opAbcd(c *CPU, op uint16) { bcdOp(c, op, true) }
func opSbcd(c *CPU, op uint16) { bcdOp(c, op, false) }

func opExg(c *CPU, op uint16) {
	rx := (op >> 9) & 7
	ry := op & 7
	switch (op >> 3) & 0x1f {
	case 0x08: // Dx <-> Dy
		c.D[rx], c.D[ry] = c.D[ry], c.D[rx]
	case 0x09: // Ax <-> Ay
		c.A[rx], c.A[ry] = c.A[ry], c.A[rx]
	default: // Dx <-> Ay
		c.D[rx], c.A[ry] = c.A[ry], c.D[rx]
	}
	c.Cycles += 6
}

func opMulu(c *CPU, op uint16) {
	dn := (op >> 9) & 7
	mode, reg := (op>>3)&7, op&7
	src := c.eaLoad(c.eaDecode(mode, reg, Word), Word) & 0xffff
	res := src * (c.D[dn] & 0xffff)
	c.D[dn] = res
	c.setLogicFlags(res, Long)
	c.Cycles += 54 + eaCost(mode, reg, Word)
}

func opMuls(c *CPU, op uint16) {
	dn := (op >> 9) & 7
	mode, reg := (op>>3)&7, op&7
	src := int32(int16(uint16(c.eaLoad(c.eaDecode(mode, reg, Word), Word))))
	res := uint32(src * int32(int16(uint16(c.D[dn]))))
	c.D[dn] = res
	c.setLogicFlags(res, Long)
	c.Cycles += 54 + eaCost(mode, reg, Word)
}

func opDivu(c *CPU, op uint16) {
	dn := (op >> 9) & 7
	mode, reg := (op>>3)&7, op&7
	src := c.eaLoad(c.eaDecode(mode, reg, Word), Word) & 0xffff
	c.FlagC = false // DIVU always clears carry, overflow or not
	if src == 0 {
		c.Cycles += 38 + eaCost(mode, reg, Word)
		c.Exception(VecDivZero)
		return
	}
	dst := c.D[dn]
	quot := dst / src
	rem := dst % src
	if quot > 0xffff {
		c.FlagV = true
		c.Cycles += 10 + eaCost(mode, reg, Word)
		return
	}
	c.Cycles += 140 + eaCost(mode, reg, Word)
	c.FlagV = false
	c.FlagZ = quot&0xffff == 0
	c.FlagN = quot&0x8000 != 0
	c.D[dn] = rem<<16 | quot&0xffff
}

func opDivs(c *CPU, op uint16) {
	dn := (op >> 9) & 7
	mode, reg := (op>>3)&7, op&7
	src := int32(int16(uint16(c.eaLoad(c.eaDecode(mode, reg, Word), Word))))
	c.FlagC = false // DIVS always clears carry, overflow or not
	if src == 0 {
		c.Cycles += 38 + eaCost(mode, reg, Word)
		c.Exception(VecDivZero)
		return
	}
	dst := int32(c.D[dn])
	// The 68000 special-cases the one division that cannot be represented.
	if uint32(dst) == 0x80000000 && src == -1 {
		c.Cycles += 158 + eaCost(mode, reg, Word)
		c.FlagV = true
		c.FlagN = false
		c.FlagZ = true
		c.FlagC = false
		c.D[dn] = 0
		return
	}
	quot := dst / src
	rem := dst % src
	if quot > 32767 || quot < -32768 {
		c.FlagV = true
		c.Cycles += 10 + eaCost(mode, reg, Word)
		return
	}
	c.Cycles += 158 + eaCost(mode, reg, Word)
	c.FlagV = false
	c.FlagZ = quot == 0
	c.FlagN = quot < 0
	c.D[dn] = uint32(rem)<<16 | uint32(quot)&0xffff
}

// --- line E: shifts and rotates ------------------------------------------

const (
	shAS = iota
	shLS
	shROX
	shRO
)

func (c *CPU) doShift(kind int, left bool, v uint32, cnt uint32, size int) uint32 {
	m := sizeMask(size)
	sm := msbMask(size)
	r := v & m

	if cnt == 0 {
		if kind == shROX {
			c.FlagC = c.FlagX
		} else {
			c.FlagC = false
		}
		c.FlagV = false
		c.FlagN = r&sm != 0
		c.FlagZ = r == 0
		return r
	}

	var last bool
	c.FlagV = false

	switch kind {
	case shAS:
		if left {
			for i := uint32(0); i < cnt; i++ {
				before := r & sm
				last = before != 0
				r = (r << 1) & m
				if r&sm != before {
					c.FlagV = true
				}
			}
		} else {
			sign := r & sm
			for i := uint32(0); i < cnt; i++ {
				last = r&1 != 0
				r = ((r >> 1) | sign) & m
			}
			// Once the shift count passes the operand width the carry
			// reflects the original bit at that position, which is zero -
			// not the sign bits being shifted through.
			if cnt > sizeBits(size) {
				last = false
			}
		}
		c.FlagC, c.FlagX = last, last
	case shLS:
		if left {
			for i := uint32(0); i < cnt; i++ {
				last = r&sm != 0
				r = (r << 1) & m
			}
		} else {
			for i := uint32(0); i < cnt; i++ {
				last = r&1 != 0
				r >>= 1
			}
		}
		c.FlagC, c.FlagX = last, last
	case shRO:
		if left {
			for i := uint32(0); i < cnt; i++ {
				last = r&sm != 0
				r = ((r << 1) | b2u(last)) & m
			}
		} else {
			for i := uint32(0); i < cnt; i++ {
				last = r&1 != 0
				r = (r >> 1) & m
				if last {
					r |= sm
				}
			}
		}
		c.FlagC = last
	case shROX:
		if left {
			for i := uint32(0); i < cnt; i++ {
				bit := r&sm != 0
				r = ((r << 1) | b2u(c.FlagX)) & m
				c.FlagX = bit
			}
		} else {
			for i := uint32(0); i < cnt; i++ {
				bit := r&1 != 0
				r = (r >> 1) & m
				if c.FlagX {
					r |= sm
				}
				c.FlagX = bit
			}
		}
		c.FlagC = c.FlagX
	}

	c.FlagN = r&sm != 0
	c.FlagZ = r == 0
	return r
}

func opShiftReg(c *CPU, op uint16) {
	size := int((op >> 6) & 3)
	left := op&0x0100 != 0
	kind := int((op >> 3) & 3)
	reg := op & 7

	var cnt uint32
	if op&0x0020 != 0 { // count in a data register, modulo 64
		cnt = c.D[(op>>9)&7] & 63
	} else {
		cnt = uint32((op >> 9) & 7)
		if cnt == 0 {
			cnt = 8
		}
	}

	res := c.doShift(kind, left, c.D[reg], cnt, size)
	c.D[reg] = insertSize(c.D[reg], size, res)

	base := int64(6)
	if size == Long {
		base = 8
	}
	c.Cycles += base + 2*int64(cnt)
}

func opShiftMem(c *CPU, op uint16) {
	kind := int((op >> 9) & 3)
	left := op&0x0100 != 0
	mode, reg := (op>>3)&7, op&7
	e := c.eaDecode(mode, reg, Word)
	v := c.eaLoad(e, Word)
	c.eaStore(e, Word, c.doShift(kind, left, v, 1, Word))
	c.Cycles += 8 + eaCost(mode, reg, Word)
}
