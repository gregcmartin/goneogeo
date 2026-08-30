package z80

// State is a serialisable snapshot of the CPU, excluding bus wiring.
type State struct {
	A, F, B, C, D, E, H, L         uint8
	A_, F_, B_, C_, D_, E_, H_, L_ uint8
	IX, IY                         uint16
	SP, PC, WZ                     uint16
	I, R                           uint8
	IFF1, IFF2                     bool
	IM                             uint8
	Halted                         bool
	EIPending                      bool
	Q, PrevQ                       uint8
	IRQ, NMI                       bool
	IrqVector                      uint8
	Cycles                         int64
}

// Snapshot captures the CPU.
func (c *CPU) Snapshot() State {
	return State{
		A: c.A, F: c.F, B: c.B, C: c.C, D: c.D, E: c.E, H: c.H, L: c.L,
		A_: c.A_, F_: c.F_, B_: c.B_, C_: c.C_, D_: c.D_, E_: c.E_, H_: c.H_, L_: c.L_,
		IX: c.IX, IY: c.IY, SP: c.SP, PC: c.PC, WZ: c.WZ,
		I: c.I, R: c.R, IFF1: c.IFF1, IFF2: c.IFF2, IM: c.IM,
		Halted: c.Halted, EIPending: c.EIPending, Q: c.Q, PrevQ: c.prevQ,
		IRQ: c.IRQ, NMI: c.NMI, IrqVector: c.IrqVector, Cycles: c.Cycles,
	}
}

// Restore puts the CPU back into a snapshotted state.
func (c *CPU) Restore(s State) {
	c.A, c.F, c.B, c.C, c.D, c.E, c.H, c.L = s.A, s.F, s.B, s.C, s.D, s.E, s.H, s.L
	c.A_, c.F_, c.B_, c.C_ = s.A_, s.F_, s.B_, s.C_
	c.D_, c.E_, c.H_, c.L_ = s.D_, s.E_, s.H_, s.L_
	c.IX, c.IY, c.SP, c.PC, c.WZ = s.IX, s.IY, s.SP, s.PC, s.WZ
	c.I, c.R, c.IFF1, c.IFF2, c.IM = s.I, s.R, s.IFF1, s.IFF2, s.IM
	c.Halted, c.EIPending, c.Q, c.prevQ = s.Halted, s.EIPending, s.Q, s.PrevQ
	c.IRQ, c.NMI, c.IrqVector, c.Cycles = s.IRQ, s.NMI, s.IrqVector, s.Cycles
}
