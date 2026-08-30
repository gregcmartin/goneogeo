// Package m68k implements a Motorola 68000 interpreter sufficient for
// Neo Geo emulation (full user + supervisor instruction set, autovectored
// interrupts, and the standard exception vectors).
package m68k

// Bus is the memory interface the CPU talks to. All addresses are 24-bit;
// the CPU masks them before every access.
type Bus interface {
	Read8(addr uint32) uint8
	Read16(addr uint32) uint16
	Write8(addr uint32, v uint8)
	Write16(addr uint32, v uint16)
}

// Size selectors used throughout the core.
const (
	Byte = 0
	Word = 1
	Long = 2
)

// Status register bits.
const (
	SRCarry    = 0x0001
	SROverflow = 0x0002
	SRZero     = 0x0004
	SRNegative = 0x0008
	SRExtend   = 0x0010
	SRIntMask  = 0x0700
	SRSuper    = 0x2000
	SRTrace    = 0x8000
)

// Exception vector numbers.
const (
	VecReset      = 0
	VecBusError   = 2
	VecAddressErr = 3
	VecIllegal    = 4
	VecDivZero    = 5
	VecChk        = 6
	VecTrapV      = 7
	VecPrivilege  = 8
	VecTrace      = 9
	VecLineA      = 10
	VecLineF      = 11
	VecUninitIRQ  = 15
	VecSpurious   = 24
	VecAutoLevel1 = 25
	VecTrapBase   = 32
)

// CPU is a 68000 execution context.
type CPU struct {
	D  [8]uint32
	A  [8]uint32 // A[7] is the active stack pointer
	PC uint32

	USP uint32 // inactive user stack pointer (valid while in supervisor mode)
	SSP uint32 // inactive supervisor stack pointer (valid while in user mode)

	// Condition codes are kept unpacked for speed; SR() repacks them.
	FlagC, FlagV, FlagZ, FlagN, FlagX bool

	IntMask uint8 // SR bits 10-8
	Super   bool
	Trace   bool

	// IRQ is the level currently asserted on IPL0-2 (0 = none, 7 = NMI).
	IRQ int

	Stopped bool // STOP instruction executed, waiting for interrupt
	Halted  bool // double bus fault

	ir      uint16 // opcode currently executing, reported in fault frames
	faulted bool   // set when the current instruction aborted

	Cycles int64 // cycles consumed; the scheduler drains this

	Bus Bus

	// IrqAck, when non-nil, is called with the interrupt level being taken and
	// returns the vector number. Return -1 for autovector.
	IrqAck func(level int) int

	// ResetOut, when non-nil, is called when the RESET instruction executes.
	ResetOut func()

	// OnStep, when non-nil, is called before every instruction. Intended for
	// debugging only.
	OnStep func(c *CPU)

	stopPending bool
}

// SR packs the status register.
func (c *CPU) SR() uint16 {
	sr := uint16(c.IntMask&7) << 8
	if c.FlagC {
		sr |= SRCarry
	}
	if c.FlagV {
		sr |= SROverflow
	}
	if c.FlagZ {
		sr |= SRZero
	}
	if c.FlagN {
		sr |= SRNegative
	}
	if c.FlagX {
		sr |= SRExtend
	}
	if c.Super {
		sr |= SRSuper
	}
	if c.Trace {
		sr |= SRTrace
	}
	return sr
}

// CCR returns just the condition code byte.
func (c *CPU) CCR() uint16 { return c.SR() & 0x1f }

// SetCCR unpacks the condition code byte.
func (c *CPU) SetCCR(v uint16) {
	c.FlagC = v&SRCarry != 0
	c.FlagV = v&SROverflow != 0
	c.FlagZ = v&SRZero != 0
	c.FlagN = v&SRNegative != 0
	c.FlagX = v&SRExtend != 0
}

// SetSR unpacks the full status register, swapping stack pointers if the
// supervisor bit changes.
func (c *CPU) SetSR(v uint16) {
	c.SetCCR(v)
	c.IntMask = uint8((v & SRIntMask) >> 8)
	c.Trace = v&SRTrace != 0
	newSuper := v&SRSuper != 0
	if newSuper != c.Super {
		if c.Super {
			// leaving supervisor mode: save SSP, restore USP
			c.SSP = c.A[7]
			c.A[7] = c.USP
		} else {
			c.USP = c.A[7]
			c.A[7] = c.SSP
		}
		c.Super = newSuper
	}
}

// Reset performs a power-on reset: load SSP and PC from the vector table.
func (c *CPU) Reset() {
	c.Super = true
	c.Trace = false
	c.IntMask = 7
	c.FlagC, c.FlagV, c.FlagZ, c.FlagN, c.FlagX = false, false, false, false, false
	c.Stopped = false
	c.Halted = false
	c.A[7] = c.read32(0)
	c.SSP = c.A[7]
	c.PC = c.read32(4)
	c.Cycles += 132
}

// --- memory helpers -------------------------------------------------------

// busFault is panicked on an odd-address word or long access; Step recovers
// it and builds the group 0 exception frame.
type busFault struct {
	addr uint32
	read bool
	prog bool
}

// checkAddr raises an address error for a misaligned word or long access.
func (c *CPU) checkAddr(addr uint32, read, prog bool) {
	if addr&1 != 0 {
		panic(busFault{addr: addr, read: read, prog: prog})
	}
}

func (c *CPU) read8(addr uint32) uint32 { return uint32(c.Bus.Read8(addr & 0xffffff)) }

func (c *CPU) read16(addr uint32) uint32 {
	c.checkAddr(addr, true, false)
	return uint32(c.Bus.Read16(addr & 0xffffff))
}

func (c *CPU) read32(addr uint32) uint32 {
	c.checkAddr(addr, true, false)
	hi := uint32(c.Bus.Read16(addr & 0xffffff))
	lo := uint32(c.Bus.Read16((addr + 2) & 0xffffff))
	return hi<<16 | lo
}

func (c *CPU) write8(addr uint32, v uint32) { c.Bus.Write8(addr&0xffffff, uint8(v)) }

func (c *CPU) write16(addr uint32, v uint32) {
	c.checkAddr(addr, false, false)
	c.Bus.Write16(addr&0xffffff, uint16(v))
}

func (c *CPU) write32(addr uint32, v uint32) {
	c.checkAddr(addr, false, false)
	c.Bus.Write16(addr&0xffffff, uint16(v>>16))
	c.Bus.Write16((addr+2)&0xffffff, uint16(v))
}

// rawWrite16 bypasses the alignment check; used only while stacking an
// exception frame, where a misalignment means a double fault instead.
func (c *CPU) rawWrite16(addr uint32, v uint32) { c.Bus.Write16(addr&0xffffff, uint16(v)) }

func (c *CPU) readSize(addr uint32, size int) uint32 {
	switch size {
	case Byte:
		return c.read8(addr)
	case Word:
		return c.read16(addr)
	default:
		return c.read32(addr)
	}
}

func (c *CPU) writeSize(addr uint32, size int, v uint32) {
	switch size {
	case Byte:
		c.write8(addr, v)
	case Word:
		c.write16(addr, v)
	default:
		c.write32(addr, v)
	}
}

// fetch reads the next instruction word and advances PC.
func (c *CPU) fetch() uint16 {
	c.checkAddr(c.PC, true, true)
	v := uint16(c.Bus.Read16(c.PC & 0xffffff))
	c.PC += 2
	return v
}

func (c *CPU) fetch32() uint32 {
	c.checkAddr(c.PC, true, true)
	hi := uint32(c.Bus.Read16(c.PC & 0xffffff))
	lo := uint32(c.Bus.Read16((c.PC + 2) & 0xffffff))
	c.PC += 4
	return hi<<16 | lo
}

// setPC redirects execution, raising an address error when the target is
// misaligned. The 68000 reports this at the jump, not at the next fetch.
func (c *CPU) setPC(addr uint32) {
	c.PC = addr
	if addr&1 != 0 {
		panic(busFault{addr: addr, read: true, prog: true})
	}
}

// --- stack ----------------------------------------------------------------

func (c *CPU) push16(v uint32) {
	c.A[7] -= 2
	c.write16(c.A[7], v)
}

func (c *CPU) push32(v uint32) {
	c.A[7] -= 4
	c.write32(c.A[7], v)
}

func (c *CPU) pop16() uint32 {
	v := c.read16(c.A[7])
	c.A[7] += 2
	return v
}

func (c *CPU) pop32() uint32 {
	v := c.read32(c.A[7])
	c.A[7] += 4
	return v
}

// --- exceptions -----------------------------------------------------------

// Exception pushes a standard group 1/2 exception frame and vectors.
func (c *CPU) Exception(vec int) {
	sr := c.SR()
	if !c.Super {
		c.USP = c.A[7]
		c.A[7] = c.SSP
		c.Super = true
	}
	c.Trace = false
	c.push32(c.PC)
	c.push16(uint32(sr))
	c.PC = c.read32(uint32(vec) * 4)
	c.Cycles += 34
}

// addressError builds the seven-word group 0 exception frame. The pushed PC
// is the address of the last instruction word fetched, which is how a real
// 68000 reports the fault.
func (c *CPU) addressError(f busFault) {
	sr := c.SR()
	wasSuper := c.Super
	if !c.Super {
		c.USP = c.A[7]
		c.A[7] = c.SSP
		c.Super = true
	}
	c.Trace = false

	// A misaligned supervisor stack here would fault again; a real 68000
	// halts on that double fault.
	if c.A[7]&1 != 0 {
		c.Halted = true
		return
	}

	// Function code: supervisor adds 4, program space is 2 and data is 1.
	fc := uint32(1)
	if f.prog {
		fc = 2
	}
	if wasSuper {
		fc |= 4
	}
	status := uint32(c.ir) & 0xffe0
	if f.read {
		status |= 0x10
	}
	if f.prog {
		status |= 0x08
	}
	status |= fc

	pcFault := c.PC - 2
	if f.prog {
		pcFault = c.PC - 4
	}
	c.A[7] -= 4
	c.rawWrite16(c.A[7], pcFault>>16)
	c.rawWrite16(c.A[7]+2, pcFault)
	c.A[7] -= 2
	c.rawWrite16(c.A[7], uint32(sr))
	c.A[7] -= 2
	c.rawWrite16(c.A[7], uint32(c.ir))
	c.A[7] -= 4
	c.rawWrite16(c.A[7], f.addr>>16)
	c.rawWrite16(c.A[7]+2, f.addr)
	c.A[7] -= 2
	c.rawWrite16(c.A[7], status)

	c.PC = uint32(c.Bus.Read16(VecAddressErr*4))<<16 | uint32(c.Bus.Read16(VecAddressErr*4+2))
	c.Cycles += 50
}

// checkPrivilege raises a privilege violation when in user mode.
func (c *CPU) checkPrivilege() bool {
	if !c.Super {
		c.PC -= 2
		c.Exception(VecPrivilege)
		return false
	}
	return true
}

// SetIRQ sets the interrupt level asserted on the CPU's IPL pins.
func (c *CPU) SetIRQ(level int) { c.IRQ = level }

// checkInterrupts takes a pending interrupt if it is above the mask.
func (c *CPU) checkInterrupts() bool {
	level := c.IRQ
	if level == 0 {
		return false
	}
	if level != 7 && level <= int(c.IntMask) {
		return false
	}
	c.Stopped = false

	vec := VecAutoLevel1 + level - 1
	if c.IrqAck != nil {
		if v := c.IrqAck(level); v >= 0 {
			vec = v
		}
	}

	sr := c.SR()
	if !c.Super {
		c.USP = c.A[7]
		c.A[7] = c.SSP
		c.Super = true
	}
	c.Trace = false
	c.push32(c.PC)
	c.push16(uint32(sr))
	c.IntMask = uint8(level)
	c.PC = c.read32(uint32(vec) * 4)
	c.Cycles += 44
	return true
}

// --- execution ------------------------------------------------------------

// Step executes a single instruction (or services a pending interrupt) and
// returns the number of cycles consumed.
func (c *CPU) Step() int64 {
	start := c.Cycles

	if c.Halted {
		c.Cycles += 4
		return c.Cycles - start
	}

	c.checkInterrupts()

	if c.Stopped {
		c.Cycles += 4
		return c.Cycles - start
	}

	traced := c.Trace
	c.execOne()

	if traced && !c.Stopped && !c.faulted {
		c.Exception(VecTrace)
	}
	return c.Cycles - start
}

// execOne runs a single instruction, converting an address error into the
// corresponding exception rather than unwinding out of the core.
func (c *CPU) execOne() {
	c.faulted = false
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		f, ok := r.(busFault)
		if !ok {
			panic(r)
		}
		c.faulted = true
		c.addressError(f)
	}()
	if c.OnStep != nil {
		c.OnStep(c)
	}
	op := c.fetch()
	c.ir = op
	opTable[op](c, op)
}

// Run executes until at least n cycles have elapsed, returning the actual
// number consumed (which may overshoot by one instruction).
func (c *CPU) Run(n int64) int64 {
	target := c.Cycles + n
	for c.Cycles < target {
		if c.Halted {
			c.Cycles = target
			break
		}
		c.checkInterrupts()
		if c.Stopped {
			// Idle until the next interrupt; the scheduler will re-enter.
			c.Cycles = target
			break
		}
		traced := c.Trace
		c.execOne()
		if traced && !c.Stopped && !c.faulted {
			c.Exception(VecTrace)
		}
	}
	return c.Cycles
}
