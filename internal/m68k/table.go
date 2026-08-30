package m68k

// opTable dispatches every 16-bit opcode. Slots that do not correspond to a
// legal 68000 instruction (including legal mnemonics with illegal addressing
// modes) fall through to the illegal-instruction handler.
var opTable [65536]func(*CPU, uint16)

// Addressing mode capability flags.
const (
	fData = 1 << iota
	fMem
	fAlt
	fCtrl
)

// modeFlags[mode] for modes 0..6; mode 7 is indexed through mode7Flags.
var modeFlags = [7]uint8{
	fData | fAlt,                // Dn
	fAlt,                        // An
	fData | fMem | fAlt | fCtrl, // (An)
	fData | fMem | fAlt,         // (An)+
	fData | fMem | fAlt,         // -(An)
	fData | fMem | fAlt | fCtrl, // (d16,An)
	fData | fMem | fAlt | fCtrl, // (d8,An,Xn)
}

var mode7Flags = [8]uint8{
	fData | fMem | fAlt | fCtrl, // (xxx).W
	fData | fMem | fAlt | fCtrl, // (xxx).L
	fData | fMem | fCtrl,        // (d16,PC)
	fData | fMem | fCtrl,        // (d8,PC,Xn)
	fData | fMem,                // #imm
	0, 0, 0,
}

func eaFlags(mode, reg uint16) uint8 {
	if mode == 7 {
		return mode7Flags[reg]
	}
	return modeFlags[mode]
}

// EA constraint classes.
const (
	ckAny = iota
	ckData
	ckDataAlt
	ckMemAlt
	ckAlt
	ckControl
	ckControlAlt
)

func eaOK(mode, reg uint16, ck int) bool {
	f := eaFlags(mode, reg)
	if f == 0 {
		return false
	}
	switch ck {
	case ckAny:
		return true
	case ckData:
		return f&fData != 0
	case ckDataAlt:
		return f&fData != 0 && f&fAlt != 0
	case ckMemAlt:
		return f&fMem != 0 && f&fAlt != 0
	case ckAlt:
		return f&fAlt != 0
	case ckControl:
		return f&fCtrl != 0
	case ckControlAlt:
		return f&fCtrl != 0 && f&fAlt != 0
	}
	return false
}

func srcEA(op uint16) (uint16, uint16) { return (op >> 3) & 7, op & 7 }

type pat struct {
	mask  uint16
	match uint16
	fn    func(*CPU, uint16)
	check func(op uint16) bool
}

// vEA validates the low-six-bit effective address field.
func vEA(ck int) func(uint16) bool {
	return func(op uint16) bool {
		m, r := srcEA(op)
		return eaOK(m, r, ck)
	}
}

// vSizeEA additionally rejects the reserved size encoding.
func vSizeEA(ck int) func(uint16) bool {
	return func(op uint16) bool {
		if (op>>6)&3 == 3 {
			return false
		}
		m, r := srcEA(op)
		return eaOK(m, r, ck)
	}
}

// vAluReg validates the shared "<ea> op Dn" / "Dn op <ea>" encoding.
// allowAddrReg is set for ADD/SUB/CMP, which may read an address register
// for word and long operands.
func vAluReg(allowAddrReg bool) func(uint16) bool {
	return func(op uint16) bool {
		opmode := (op >> 6) & 7
		size := int(opmode & 3)
		if size == 3 {
			return false // handled by the ADDA/SUBA/CMPA/MUL/DIV patterns
		}
		m, r := srcEA(op)
		if opmode&4 != 0 {
			return eaOK(m, r, ckMemAlt)
		}
		if m == 1 {
			return allowAddrReg && size != Byte
		}
		return eaOK(m, r, ckData)
	}
}

func vMove(op uint16) bool {
	size := Long
	switch op >> 12 {
	case 1:
		size = Byte
	case 3:
		size = Word
	}
	sm, sr := srcEA(op)
	dm, dr := (op>>6)&7, (op>>9)&7

	// Source: An is only readable for word and long operands.
	if sm == 1 && size == Byte {
		return false
	}
	if !eaOK(sm, sr, ckAny) {
		return false
	}
	if dm == 1 { // MOVEA
		return size != Byte
	}
	return eaOK(dm, dr, ckDataAlt)
}

func vMovem(op uint16) bool {
	m, r := srcEA(op)
	if op&0x0400 != 0 { // memory to register: control modes plus (An)+
		return m == 3 || eaOK(m, r, ckControl)
	}
	// register to memory: control alterable modes plus -(An)
	return m == 4 || eaOK(m, r, ckControlAlt)
}

func vBitStatic(op uint16) bool {
	m, r := srcEA(op)
	if (op>>6)&3 == 0 { // BTST allows read-only sources
		return eaOK(m, r, ckData)
	}
	return eaOK(m, r, ckDataAlt)
}

func vShiftReg(op uint16) bool { return (op>>6)&3 != 3 }

func vExg(op uint16) bool {
	switch (op >> 3) & 0x1f {
	case 0x08, 0x09, 0x11:
		return true
	}
	return false
}

// patterns is scanned in order; the first match wins, so specific encodings
// must precede the general ones that would otherwise swallow them.
var patterns = []pat{
	// ---- line 0: immediates, bit ops, MOVEP ----
	{0xffff, 0x003c, opImmToCCR, nil}, // ORI  to CCR
	{0xffff, 0x007c, opImmToSR, nil},  // ORI  to SR
	{0xffff, 0x023c, opImmToCCR, nil}, // ANDI to CCR
	{0xffff, 0x027c, opImmToSR, nil},  // ANDI to SR
	{0xffff, 0x0a3c, opImmToCCR, nil}, // EORI to CCR
	{0xffff, 0x0a7c, opImmToSR, nil},  // EORI to SR
	{0xf138, 0x0108, opMovep, nil},
	{0xf100, 0x0100, opBitDynamic, vBitStatic},
	{0xff00, 0x0800, opBitStatic, vBitStatic},
	{0xff00, 0x0000, opImmALU, vSizeEA(ckDataAlt)}, // ORI
	{0xff00, 0x0200, opImmALU, vSizeEA(ckDataAlt)}, // ANDI
	{0xff00, 0x0400, opImmALU, vSizeEA(ckDataAlt)}, // SUBI
	{0xff00, 0x0600, opImmALU, vSizeEA(ckDataAlt)}, // ADDI
	{0xff00, 0x0a00, opImmALU, vSizeEA(ckDataAlt)}, // EORI
	{0xff00, 0x0c00, opImmALU, vSizeEA(ckData)},    // CMPI

	// ---- lines 1-3: MOVE ----
	{0xf000, 0x1000, opMove, vMove},
	{0xf000, 0x2000, opMove, vMove},
	{0xf000, 0x3000, opMove, vMove},

	// ---- line 4: miscellaneous ----
	{0xffff, 0x4afc, opIllegal, nil},
	{0xffff, 0x4e70, opReset, nil},
	{0xffff, 0x4e71, opNop, nil},
	{0xffff, 0x4e72, opStop, nil},
	{0xffff, 0x4e73, opRte, nil},
	{0xffff, 0x4e75, opRts, nil},
	{0xffff, 0x4e76, opTrapv, nil},
	{0xffff, 0x4e77, opRtr, nil},
	{0xfff0, 0x4e60, opMoveUSP, nil},
	{0xfff0, 0x4e40, opTrap, nil},
	{0xfff8, 0x4e50, opLink, nil},
	{0xfff8, 0x4e58, opUnlk, nil},
	{0xffc0, 0x4e80, opJsr, vEA(ckControl)},
	{0xffc0, 0x4ec0, opJmp, vEA(ckControl)},
	{0xfff8, 0x4840, opSwap, nil},
	{0xffb8, 0x4880, opExt, nil},
	{0xffc0, 0x4800, opNbcd, vEA(ckDataAlt)},
	{0xffc0, 0x4840, opPea, vEA(ckControl)},
	{0xfb80, 0x4880, opMovem, vMovem},
	{0xffc0, 0x40c0, opMoveFromSR, vEA(ckDataAlt)},
	{0xffc0, 0x44c0, opMoveToCCR, vEA(ckData)},
	{0xffc0, 0x46c0, opMoveToSR, vEA(ckData)},
	{0xffc0, 0x4ac0, opTas, vEA(ckDataAlt)},
	{0xff00, 0x4000, opNegx, vSizeEA(ckDataAlt)},
	{0xff00, 0x4200, opClr, vSizeEA(ckDataAlt)},
	{0xff00, 0x4400, opNeg, vSizeEA(ckDataAlt)},
	{0xff00, 0x4600, opNot, vSizeEA(ckDataAlt)},
	{0xff00, 0x4a00, opTst, vSizeEA(ckDataAlt)},
	{0xf1c0, 0x4180, opChk, vEA(ckData)},
	{0xf1c0, 0x41c0, opLea, vEA(ckControl)},

	// ---- line 5: ADDQ/SUBQ/Scc/DBcc ----
	{0xf0f8, 0x50c8, opDbcc, nil},
	{0xf0c0, 0x50c0, opScc, vEA(ckDataAlt)},
	{0xf000, 0x5000, opAddqSubq, func(op uint16) bool {
		if (op>>6)&3 == 3 {
			return false
		}
		m, r := srcEA(op)
		if m == 1 {
			return (op>>6)&3 != Byte
		}
		return eaOK(m, r, ckAlt)
	}},

	// ---- lines 6-7 ----
	{0xf000, 0x6000, opBranch, nil},
	{0xf100, 0x7000, opMoveq, nil},

	// ---- line 8: OR / DIV / SBCD ----
	{0xf1f0, 0x8100, opSbcd, nil},
	{0xf1c0, 0x80c0, opDivu, vEA(ckData)},
	{0xf1c0, 0x81c0, opDivs, vEA(ckData)},
	{0xf000, 0x8000, opOr, vAluReg(false)},

	// ---- line 9: SUB ----
	{0xf130, 0x9100, opSubx, func(op uint16) bool { return (op>>6)&3 != 3 }},
	{0xf0c0, 0x90c0, opSuba, vEA(ckAny)},
	{0xf000, 0x9000, opSub, vAluReg(true)},

	// ---- line A ----
	{0xf000, 0xa000, opLineA, nil},

	// ---- line B: CMP / EOR ----
	{0xf138, 0xb108, opCmpm, func(op uint16) bool { return (op>>6)&3 != 3 }},
	{0xf0c0, 0xb0c0, opCmpa, vEA(ckAny)},
	{0xf100, 0xb100, opEor, vSizeEA(ckDataAlt)},
	{0xf000, 0xb000, opCmp, func(op uint16) bool {
		size := int((op >> 6) & 3)
		if size == 3 {
			return false
		}
		m, r := srcEA(op)
		if m == 1 {
			return size != Byte
		}
		return eaOK(m, r, ckData)
	}},

	// ---- line C: AND / MUL / ABCD / EXG ----
	{0xf1f0, 0xc100, opAbcd, nil},
	{0xf1f8, 0xc140, opExg, vExg},
	{0xf1f8, 0xc148, opExg, vExg},
	{0xf1f8, 0xc188, opExg, vExg},
	{0xf1c0, 0xc0c0, opMulu, vEA(ckData)},
	{0xf1c0, 0xc1c0, opMuls, vEA(ckData)},
	{0xf000, 0xc000, opAnd, vAluReg(false)},

	// ---- line D: ADD ----
	{0xf130, 0xd100, opAddx, func(op uint16) bool { return (op>>6)&3 != 3 }},
	{0xf0c0, 0xd0c0, opAdda, vEA(ckAny)},
	{0xf000, 0xd000, opAdd, vAluReg(true)},

	// ---- line E: shifts and rotates ----
	{0xf8c0, 0xe0c0, opShiftMem, vEA(ckMemAlt)},
	{0xf000, 0xe000, opShiftReg, vShiftReg},

	// ---- line F ----
	{0xf000, 0xf000, opLineF, nil},
}

func init() {
	for i := range opTable {
		opTable[i] = opIllegal
	}
	for op := 0; op < 65536; op++ {
		o := uint16(op)
		for _, p := range patterns {
			if o&p.mask != p.match {
				continue
			}
			if p.check != nil && !p.check(o) {
				// A more general pattern may still legally claim this slot.
				continue
			}
			opTable[op] = p.fn
			break
		}
	}
}
