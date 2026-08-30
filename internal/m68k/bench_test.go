package m68k

import "testing"

// benchBus is a plain 16MB RAM with no device decoding.
type benchBus struct{ mem []byte }

func (b *benchBus) Read8(a uint32) uint8 { return b.mem[a&0xffffff] }
func (b *benchBus) Read16(a uint32) uint16 {
	a &= 0xffffff
	return uint16(b.mem[a])<<8 | uint16(b.mem[a+1])
}
func (b *benchBus) Write8(a uint32, v uint8) { b.mem[a&0xffffff] = v }
func (b *benchBus) Write16(a uint32, v uint16) {
	a &= 0xffffff
	b.mem[a] = uint8(v >> 8)
	b.mem[a+1] = uint8(v)
}

// BenchmarkLoop runs a tight loop of representative instructions so the
// per-instruction cost can be compared against the 12MHz budget.
func BenchmarkLoop(b *testing.B) {
	bus := &benchBus{mem: make([]byte, 1<<24)}
	prog := []uint16{
		0x2200,                 // move.l d0,d1
		0xd282,                 // add.l  d2,d1
		0x0c81, 0x0000, 0x1000, // cmpi.l #$1000,d1
		0x6d02,                 // blt.s  +2
		0x4841,                 // swap   d1
		0x23c1, 0x0020, 0x0000, // move.l d1,($200000).l
		0x2039, 0x0020, 0x0000, // move.l ($200000).l,d0
		0xe288,                 // lsr.l  #1,d0
		0x4e71,                 // nop
		0x4ef9, 0x0000, 0x0400, // jmp ($400).l
	}
	for i, w := range prog {
		bus.Write16(0x400+uint32(i)*2, w)
	}
	c := &CPU{Bus: bus}
	c.PC = 0x400
	c.Super = true
	c.A[7] = 0x8000

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Step()
	}
	b.ReportMetric(float64(c.Cycles)/b.Elapsed().Seconds()/1e6, "MHz-emulated")
}
