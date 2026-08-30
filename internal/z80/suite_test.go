package z80

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The SingleStepTests/z80 suite (JSMoo generated).
var suiteDir = flag.String("z80dir", "ref/z80tests", "directory of z80 json test files")
var showFail = flag.Int("failures", 3, "failing cases to print per file")
var dumpOnly = flag.String("only", "", "comma separated file stems to run")

type zstate struct {
	PC, SP                 uint16
	A, B, C, D, E, F, H, L uint8
	I, R                   uint8
	EI                     int
	WZ                     uint16
	IX, IY                 uint16
	AF_, BC_, DE_, HL_     uint16
	IM                     uint8
	P, Q                   uint8
	IFF1, IFF2             int
	RAM                    [][2]int
}

type zcase struct {
	Name    string               `json:"name"`
	Initial zstate               `json:"initial"`
	Final   zstate               `json:"final"`
	Cycles  [][3]json.RawMessage `json:"cycles"`
}

// zbus is a flat 64KB memory with a queue of I/O read results taken from the
// recorded bus cycles.
type zbus struct {
	mem     [0x10000]uint8
	inQueue []uint8
	inPos   int
	writes  map[uint16]uint8
	outs    []uint16
}

func (b *zbus) Read(a uint16) uint8 { return b.mem[a] }
func (b *zbus) Write(a uint16, v uint8) {
	b.mem[a] = v
	b.writes[a] = v
}
func (b *zbus) In(p uint16) uint8 {
	if b.inPos < len(b.inQueue) {
		v := b.inQueue[b.inPos]
		b.inPos++
		return v
	}
	return 0
}
func (b *zbus) Out(p uint16, v uint8) { b.outs = append(b.outs, p) }

// ioReads pulls the values the recorded cycles returned for IORQ+RD cycles.
func ioReads(cycles [][3]json.RawMessage) []uint8 {
	var out []uint8
	for i, cy := range cycles {
		var flags string
		if json.Unmarshal(cy[2], &flags) != nil {
			continue
		}
		if !strings.Contains(flags, "i") || !strings.Contains(flags, "r") {
			continue
		}
		// The latched value appears on a following cycle entry.
		for j := i; j < len(cycles) && j <= i+2; j++ {
			var v *int
			if json.Unmarshal(cycles[j][1], &v) == nil && v != nil {
				out = append(out, uint8(*v))
				break
			}
		}
	}
	return out
}

func loadZCases(path string) ([]zcase, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Name    string               `json:"name"`
		Initial map[string]any       `json:"initial"`
		Final   map[string]any       `json:"final"`
		Cycles  [][3]json.RawMessage `json:"cycles"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]zcase, len(raw))
	for i, r := range raw {
		out[i].Name = r.Name
		out[i].Cycles = r.Cycles
		fill(&out[i].Initial, r.Initial)
		fill(&out[i].Final, r.Final)
	}
	return out, nil
}

func fill(s *zstate, m map[string]any) {
	n := func(k string) uint32 {
		if v, ok := m[k]; ok {
			if f, ok := v.(float64); ok {
				return uint32(f)
			}
		}
		return 0
	}
	s.PC, s.SP = uint16(n("pc")), uint16(n("sp"))
	s.A, s.B, s.C, s.D = uint8(n("a")), uint8(n("b")), uint8(n("c")), uint8(n("d"))
	s.E, s.F, s.H, s.L = uint8(n("e")), uint8(n("f")), uint8(n("h")), uint8(n("l"))
	s.I, s.R = uint8(n("i")), uint8(n("r"))
	s.EI = int(n("ei"))
	s.WZ = uint16(n("wz"))
	s.IX, s.IY = uint16(n("ix")), uint16(n("iy"))
	s.AF_, s.BC_ = uint16(n("af_")), uint16(n("bc_"))
	s.DE_, s.HL_ = uint16(n("de_")), uint16(n("hl_"))
	s.IM = uint8(n("im"))
	s.P, s.Q = uint8(n("p")), uint8(n("q"))
	s.IFF1, s.IFF2 = int(n("iff1")), int(n("iff2"))
	if v, ok := m["ram"]; ok {
		for _, e := range v.([]any) {
			pair := e.([]any)
			s.RAM = append(s.RAM, [2]int{int(pair[0].(float64)), int(pair[1].(float64))})
		}
	}
}

func runZCase(bus *zbus, c *CPU, tc *zcase) (bool, string) {
	in := &tc.Initial
	for _, e := range in.RAM {
		bus.mem[uint16(e[0])] = uint8(e[1])
	}
	bus.inQueue = ioReads(tc.Cycles)
	bus.inPos = 0
	bus.outs = bus.outs[:0]
	for k := range bus.writes {
		delete(bus.writes, k)
	}

	c.PC, c.SP = in.PC, in.SP
	c.A, c.B, c.C, c.D = in.A, in.B, in.C, in.D
	c.E, c.F, c.H, c.L = in.E, in.F, in.H, in.L
	c.I, c.R = in.I, in.R
	c.EIPending = in.EI != 0
	c.WZ = in.WZ
	c.IX, c.IY = in.IX, in.IY
	c.A_, c.F_ = uint8(in.AF_>>8), uint8(in.AF_)
	c.B_, c.C_ = uint8(in.BC_>>8), uint8(in.BC_)
	c.D_, c.E_ = uint8(in.DE_>>8), uint8(in.DE_)
	c.H_, c.L_ = uint8(in.HL_>>8), uint8(in.HL_)
	c.IM = in.IM
	c.Q = in.Q
	c.IFF1, c.IFF2 = in.IFF1 != 0, in.IFF2 != 0
	c.Halted = false
	c.IRQ, c.NMI = false, false
	c.Cycles = 0

	c.Step()

	w := tc.Final
	var d []string
	chk := func(name string, got, want uint32) {
		if got != want {
			d = append(d, fmt.Sprintf("%s=%x want %x", name, got, want))
		}
	}
	chk("A", uint32(c.A), uint32(w.A))
	chk("F", uint32(c.F), uint32(w.F))
	chk("B", uint32(c.B), uint32(w.B))
	chk("C", uint32(c.C), uint32(w.C))
	chk("D", uint32(c.D), uint32(w.D))
	chk("E", uint32(c.E), uint32(w.E))
	chk("H", uint32(c.H), uint32(w.H))
	chk("L", uint32(c.L), uint32(w.L))
	chk("I", uint32(c.I), uint32(w.I))
	chk("R", uint32(c.R), uint32(w.R))
	chk("IX", uint32(c.IX), uint32(w.IX))
	chk("IY", uint32(c.IY), uint32(w.IY))
	chk("PC", uint32(c.PC), uint32(w.PC))
	chk("SP", uint32(c.SP), uint32(w.SP))
	chk("WZ", uint32(c.WZ), uint32(w.WZ))
	chk("AF_", uint32(c.A_)<<8|uint32(c.F_), uint32(w.AF_))
	chk("BC_", uint32(c.B_)<<8|uint32(c.C_), uint32(w.BC_))
	chk("DE_", uint32(c.D_)<<8|uint32(c.E_), uint32(w.DE_))
	chk("HL_", uint32(c.H_)<<8|uint32(c.L_), uint32(w.HL_))
	chk("IM", uint32(c.IM), uint32(w.IM))
	chk("Q", uint32(c.Q), uint32(w.Q))
	chk("IFF1", b2i(c.IFF1), uint32(w.IFF1))
	chk("IFF2", b2i(c.IFF2), uint32(w.IFF2))
	chk("EI", b2i(c.EIPending), uint32(w.EI))

	for _, e := range w.RAM {
		if got := bus.mem[uint16(e[0])]; got != uint8(e[1]) {
			d = append(d, fmt.Sprintf("mem[%04x]=%02x want %02x", e[0], got, e[1]))
		}
	}

	// Clear touched memory so cases stay independent.
	for _, e := range in.RAM {
		bus.mem[uint16(e[0])] = 0
	}
	for _, e := range w.RAM {
		bus.mem[uint16(e[0])] = 0
	}
	for a := range bus.writes {
		bus.mem[a] = 0
	}
	return len(d) == 0, strings.Join(d, ", ")
}

func b2i(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func TestZ80Suite(t *testing.T) {
	dir := *suiteDir
	if !filepath.IsAbs(dir) {
		dir = filepath.Join("..", "..", dir)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) == 0 {
		t.Skipf("no z80 test suite in %s", dir)
	}
	if *dumpOnly != "" {
		var keep []string
		for _, want := range strings.Split(*dumpOnly, ",") {
			for _, f := range files {
				if strings.TrimSuffix(filepath.Base(f), ".json") == want {
					keep = append(keep, f)
				}
			}
		}
		files = keep
	}
	sort.Strings(files)

	bus := &zbus{writes: make(map[uint16]uint8)}
	cpu := &CPU{Bus: bus}

	type stat struct {
		name       string
		pass, fail int
	}
	var stats []stat
	totalPass, totalFail := 0, 0

	for _, f := range files {
		cases, err := loadZCases(f)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
			continue
		}
		s := stat{name: strings.TrimSuffix(filepath.Base(f), ".json")}
		shown := 0
		for i := range cases {
			ok, detail := runZCase(bus, cpu, &cases[i])
			if ok {
				s.pass++
			} else {
				s.fail++
				if shown < *showFail {
					t.Logf("FAIL %s :: %s :: %s", s.name, cases[i].Name, detail)
					shown++
				}
			}
		}
		totalPass += s.pass
		totalFail += s.fail
		stats = append(stats, s)
	}

	sort.Slice(stats, func(i, j int) bool { return stats[i].fail > stats[j].fail })
	shown := 0
	for _, s := range stats {
		if s.fail == 0 || shown >= 40 {
			continue
		}
		t.Logf("%-8s pass=%4d fail=%4d", s.name, s.pass, s.fail)
		shown++
	}
	t.Logf("TOTAL pass=%d fail=%d (%.3f%%)", totalPass, totalFail,
		100*float64(totalPass)/float64(totalPass+totalFail))
	if totalFail > 0 {
		t.Errorf("%d failing z80 cases", totalFail)
	}
}
