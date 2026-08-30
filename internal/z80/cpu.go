// Package z80 implements a complete Zilog Z80 interpreter, including the
// undocumented flag behaviour and the internal WZ (MEMPTR) register that the
// Neo Geo sound driver's timing depends on.
package z80

// Bus is the memory and I/O interface.
type Bus interface {
	Read(addr uint16) uint8
	Write(addr uint16, v uint8)
	In(port uint16) uint8
	Out(port uint16, v uint8)
}

// Flag bits.
const (
	FlagC  = 0x01
	FlagN  = 0x02
	FlagPV = 0x04
	Flag3  = 0x08
	FlagH  = 0x10
	Flag5  = 0x20
	FlagZ  = 0x40
	FlagS  = 0x80
	Flag53 = Flag3 | Flag5
)

// CPU is a Z80 execution context.
type CPU struct {
	A, F, B, C, D, E, H, L         uint8
	A_, F_, B_, C_, D_, E_, H_, L_ uint8

	IX, IY uint16
	SP, PC uint16
	WZ     uint16 // internal pointer, observable through BIT n,(HL) and friends

	I uint8
	R uint8 // only bits 0-6 increment; bit 7 is held

	IFF1, IFF2 bool
	IM         uint8

	Halted bool

	// EIPending suppresses interrupts for one instruction after EI.
	EIPending bool

	// Q mirrors F after any instruction that wrote flags, and is zero
	// otherwise. SCF and CCF derive their undocumented bits from it.
	Q     uint8
	prevQ uint8

	// IRQ is the state of the /INT pin, NMI a pending edge on /NMI.
	IRQ bool
	NMI bool

	// IrqVector supplies the byte placed on the bus during an IM 0/IM 2
	// acknowledge cycle.
	IrqVector uint8

	Cycles int64
	Bus    Bus
}

// Reset returns the CPU to its power-on state.
func (c *CPU) Reset() {
	c.PC, c.SP = 0, 0xffff
	c.A, c.F = 0xff, 0xff
	c.I, c.R = 0, 0
	c.IFF1, c.IFF2 = false, false
	c.IM = 0
	c.Halted = false
	c.EIPending = false
	c.Q = 0
	c.WZ = 0
}

// --- register pair helpers -----------------------------------------------

func (c *CPU) BC() uint16 { return uint16(c.B)<<8 | uint16(c.C) }
func (c *CPU) DE() uint16 { return uint16(c.D)<<8 | uint16(c.E) }
func (c *CPU) HL() uint16 { return uint16(c.H)<<8 | uint16(c.L) }
func (c *CPU) AF() uint16 { return uint16(c.A)<<8 | uint16(c.F) }

func (c *CPU) SetBC(v uint16) { c.B, c.C = uint8(v>>8), uint8(v) }
func (c *CPU) SetDE(v uint16) { c.D, c.E = uint8(v>>8), uint8(v) }
func (c *CPU) SetHL(v uint16) { c.H, c.L = uint8(v>>8), uint8(v) }
func (c *CPU) SetAF(v uint16) { c.A, c.F = uint8(v>>8), uint8(v) }

// --- bus access with timing ----------------------------------------------

func (c *CPU) read(addr uint16) uint8 {
	c.Cycles += 3
	return c.Bus.Read(addr)
}

func (c *CPU) write(addr uint16, v uint8) {
	c.Cycles += 3
	c.Bus.Write(addr, v)
}

func (c *CPU) in(port uint16) uint8 {
	c.Cycles += 4
	return c.Bus.In(port)
}

func (c *CPU) out(port uint16, v uint8) {
	c.Cycles += 4
	c.Bus.Out(port, v)
}

// fetch performs an M1 opcode fetch and refreshes R.
func (c *CPU) fetch() uint8 {
	c.Cycles += 4
	v := c.Bus.Read(c.PC)
	c.PC++
	c.R = c.R&0x80 | (c.R+1)&0x7f
	return v
}

// fetchNoR is the second opcode byte of a DDCB/FDCB group, which does not
// refresh R.
func (c *CPU) fetchNoR() uint8 {
	c.Cycles += 3
	v := c.Bus.Read(c.PC)
	c.PC++
	return v
}

func (c *CPU) imm8() uint8 {
	v := c.read(c.PC)
	c.PC++
	return v
}

func (c *CPU) imm16() uint16 {
	lo := uint16(c.imm8())
	hi := uint16(c.imm8())
	return hi<<8 | lo
}

func (c *CPU) push(v uint16) {
	c.SP--
	c.write(c.SP, uint8(v>>8))
	c.SP--
	c.write(c.SP, uint8(v))
}

func (c *CPU) pop() uint16 {
	lo := uint16(c.read(c.SP))
	c.SP++
	hi := uint16(c.read(c.SP))
	c.SP++
	return hi<<8 | lo
}

// idle burns internal cycles that do not touch the bus.
func (c *CPU) idle(n int64) { c.Cycles += n }

// --- flag helpers ---------------------------------------------------------

// parityTable[v] holds FlagPV when v has even parity.
var parityTable [256]uint8

// sz53Table[v] holds the S, Z, F5 and F3 bits for v.
var sz53Table [256]uint8

// sz53pTable[v] adds parity to sz53Table.
var sz53pTable [256]uint8

func init() {
	for i := 0; i < 256; i++ {
		v := uint8(i)
		var f uint8
		if v&0x80 != 0 {
			f |= FlagS
		}
		if v == 0 {
			f |= FlagZ
		}
		f |= v & Flag53
		sz53Table[i] = f

		bits := 0
		for b := 0; b < 8; b++ {
			if v&(1<<uint(b)) != 0 {
				bits++
			}
		}
		var p uint8
		if bits%2 == 0 {
			p = FlagPV
		}
		parityTable[i] = p
		sz53pTable[i] = f | p
	}
}

func (c *CPU) setFlags(f uint8) {
	c.F = f
	c.Q = f
}

// --- interrupts -----------------------------------------------------------

// SetIRQ drives the /INT pin.
func (c *CPU) SetIRQ(active bool) { c.IRQ = active }

// TriggerNMI latches a falling edge on /NMI.
func (c *CPU) TriggerNMI() { c.NMI = true }

func (c *CPU) serviceInterrupts() bool {
	if c.NMI {
		c.NMI = false
		c.Halted = false
		c.IFF2 = c.IFF1
		c.IFF1 = false
		c.R = c.R&0x80 | (c.R+1)&0x7f
		c.Cycles += 5
		c.push(c.PC)
		c.PC = 0x0066
		c.WZ = 0x0066
		c.Q = 0
		return true
	}

	if !c.IRQ || !c.IFF1 || c.EIPending {
		return false
	}

	c.Halted = false
	c.IFF1, c.IFF2 = false, false
	c.R = c.R&0x80 | (c.R+1)&0x7f
	c.Q = 0

	switch c.IM {
	case 0:
		// The device places an instruction on the bus; in practice this is
		// always an RST on Z80 systems of this era.
		c.Cycles += 6
		op := c.IrqVector
		if op&0xc7 == 0xc7 { // RST n
			c.push(c.PC)
			c.PC = uint16(op & 0x38)
			c.WZ = c.PC
		}
	case 1:
		c.Cycles += 7
		c.push(c.PC)
		c.PC = 0x0038
		c.WZ = 0x0038
	default:
		c.Cycles += 7
		c.push(c.PC)
		addr := uint16(c.I)<<8 | uint16(c.IrqVector)
		lo := uint16(c.read(addr))
		hi := uint16(c.read(addr + 1))
		c.PC = hi<<8 | lo
		c.WZ = c.PC
	}
	return true
}

// Step executes one instruction (or services an interrupt) and returns the
// number of T-states consumed.
func (c *CPU) Step() int64 {
	start := c.Cycles

	if c.serviceInterrupts() {
		return c.Cycles - start
	}

	if c.Halted {
		// HALT keeps refreshing until an interrupt arrives.
		c.Cycles += 4
		c.R = c.R&0x80 | (c.R+1)&0x7f
		return c.Cycles - start
	}

	// The one-instruction interrupt shadow after EI expires here; the
	// instruction about to run may of course re-arm it.
	c.EIPending = false
	c.execute()
	return c.Cycles - start
}

// Run executes until at least n T-states have elapsed.
func (c *CPU) Run(n int64) int64 {
	target := c.Cycles + n
	for c.Cycles < target {
		c.Step()
	}
	return c.Cycles
}
