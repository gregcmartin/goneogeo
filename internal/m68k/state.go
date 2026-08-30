package m68k

// State is a serialisable snapshot of the CPU. Bus wiring and callbacks are
// deliberately excluded; the machine reattaches those on restore.
type State struct {
	D       [8]uint32
	A       [8]uint32
	PC      uint32
	USP     uint32
	SSP     uint32
	FlagC   bool
	FlagV   bool
	FlagZ   bool
	FlagN   bool
	FlagX   bool
	IntMask uint8
	Super   bool
	Trace   bool
	IRQ     int
	Stopped bool
	Halted  bool
	IR      uint16
	Cycles  int64
}

// Snapshot captures the CPU.
func (c *CPU) Snapshot() State {
	return State{
		D: c.D, A: c.A, PC: c.PC, USP: c.USP, SSP: c.SSP,
		FlagC: c.FlagC, FlagV: c.FlagV, FlagZ: c.FlagZ, FlagN: c.FlagN, FlagX: c.FlagX,
		IntMask: c.IntMask, Super: c.Super, Trace: c.Trace,
		IRQ: c.IRQ, Stopped: c.Stopped, Halted: c.Halted,
		IR: c.ir, Cycles: c.Cycles,
	}
}

// Restore puts the CPU back into a snapshotted state.
func (c *CPU) Restore(s State) {
	c.D, c.A = s.D, s.A
	c.PC, c.USP, c.SSP = s.PC, s.USP, s.SSP
	c.FlagC, c.FlagV, c.FlagZ, c.FlagN, c.FlagX = s.FlagC, s.FlagV, s.FlagZ, s.FlagN, s.FlagX
	c.IntMask, c.Super, c.Trace = s.IntMask, s.Super, s.Trace
	c.IRQ, c.Stopped, c.Halted = s.IRQ, s.Stopped, s.Halted
	c.ir, c.Cycles = s.IR, s.Cycles
	c.faulted = false
}
