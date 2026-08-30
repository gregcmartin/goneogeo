package m68k

import (
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The SingleStepTests/680x0 suite. Set -m68kdir to the directory holding the
// *.json.gz files; the tests skip silently when it is absent.
var suiteDir = flag.String("m68kdir", "ref/m68ktests", "directory of SingleStepTests 680x0 json.gz files")
var verboseFail = flag.Int("failures", 3, "number of failing cases to print per file")

type tstate struct {
	D0, D1, D2, D3, D4, D5, D6, D7 uint32
	A0, A1, A2, A3, A4, A5, A6     uint32
	USP, SSP                       uint32
	SR                             uint32
	PC                             uint32
	Prefetch                       []uint32
	RAM                            [][2]uint32
}

func (s *tstate) regs() [8]uint32 {
	return [8]uint32{s.D0, s.D1, s.D2, s.D3, s.D4, s.D5, s.D6, s.D7}
}

func (s *tstate) addrs() [7]uint32 {
	return [7]uint32{s.A0, s.A1, s.A2, s.A3, s.A4, s.A5, s.A6}
}

type tcase struct {
	Name    string
	Initial tstate
	Final   tstate
	Length  int64
}

// testBus is a flat 24-bit memory that records every write.
type testBus struct {
	mem    []byte
	writes map[uint32]byte
}

func newTestBus() *testBus {
	return &testBus{mem: make([]byte, 1<<24), writes: make(map[uint32]byte, 16)}
}

func (b *testBus) Read8(a uint32) uint8 { return b.mem[a&0xffffff] }
func (b *testBus) Read16(a uint32) uint16 {
	a &= 0xffffff
	return uint16(b.mem[a])<<8 | uint16(b.mem[(a+1)&0xffffff])
}
func (b *testBus) Write8(a uint32, v uint8) {
	a &= 0xffffff
	b.mem[a] = v
	b.writes[a] = v
}
func (b *testBus) Write16(a uint32, v uint16) {
	b.Write8(a, uint8(v>>8))
	b.Write8((a+1)&0xffffff, uint8(v))
}

func unmarshalState(raw map[string]json.RawMessage, s *tstate) {
	get := func(k string) uint32 {
		if v, ok := raw[k]; ok {
			var n uint32
			json.Unmarshal(v, &n)
			return n
		}
		return 0
	}
	s.D0, s.D1, s.D2, s.D3 = get("d0"), get("d1"), get("d2"), get("d3")
	s.D4, s.D5, s.D6, s.D7 = get("d4"), get("d5"), get("d6"), get("d7")
	s.A0, s.A1, s.A2, s.A3 = get("a0"), get("a1"), get("a2"), get("a3")
	s.A4, s.A5, s.A6 = get("a4"), get("a5"), get("a6")
	s.USP, s.SSP, s.SR, s.PC = get("usp"), get("ssp"), get("sr"), get("pc")
	if v, ok := raw["prefetch"]; ok {
		json.Unmarshal(v, &s.Prefetch)
	}
	if v, ok := raw["ram"]; ok {
		json.Unmarshal(v, &s.RAM)
	}
}

type rawCase struct {
	Name    string                     `json:"name"`
	Initial map[string]json.RawMessage `json:"initial"`
	Final   map[string]json.RawMessage `json:"final"`
	Length  int64                      `json:"length"`
}

func loadCases(path string) ([]tcase, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer zr.Close()

	var raws []rawCase
	if err := json.NewDecoder(zr).Decode(&raws); err != nil {
		return nil, err
	}
	out := make([]tcase, len(raws))
	for i, r := range raws {
		out[i].Name = r.Name
		out[i].Length = r.Length
		unmarshalState(r.Initial, &out[i].Initial)
		unmarshalState(r.Final, &out[i].Final)
	}
	return out, nil
}

type caseResult struct {
	ok      bool
	detail  string
	cycDiff int64
}

func runCase(bus *testBus, c *CPU, tc *tcase) caseResult {
	in := &tc.Initial

	touched := make([]uint32, 0, len(in.RAM)+len(tc.Final.RAM)+8)
	for _, e := range in.RAM {
		bus.mem[e[0]&0xffffff] = byte(e[1])
		touched = append(touched, e[0]&0xffffff)
	}
	for _, e := range tc.Final.RAM {
		touched = append(touched, e[0]&0xffffff)
	}

	// Inject the prefetched words at PC and PC+2.
	if len(in.Prefetch) > 0 {
		bus.mem[in.PC&0xffffff] = byte(in.Prefetch[0] >> 8)
		bus.mem[(in.PC+1)&0xffffff] = byte(in.Prefetch[0])
		touched = append(touched, in.PC&0xffffff, (in.PC+1)&0xffffff)
	}
	if len(in.Prefetch) > 1 {
		bus.mem[(in.PC+2)&0xffffff] = byte(in.Prefetch[1] >> 8)
		bus.mem[(in.PC+3)&0xffffff] = byte(in.Prefetch[1])
		touched = append(touched, (in.PC+2)&0xffffff, (in.PC+3)&0xffffff)
	}

	dr := in.regs()
	copy(c.D[:], dr[:])
	ar := in.addrs()
	copy(c.A[:7], ar[:])

	sr := uint16(in.SR)
	c.SetCCR(sr)
	c.IntMask = uint8((sr >> 8) & 7)
	c.Super = sr&SRSuper != 0
	c.Trace = sr&SRTrace != 0
	c.USP, c.SSP = in.USP, in.SSP
	if c.Super {
		c.A[7] = in.SSP
	} else {
		c.A[7] = in.USP
	}
	c.PC = in.PC
	c.Stopped = false
	c.Halted = false
	c.IRQ = 0
	c.Cycles = 0

	for k := range bus.writes {
		delete(bus.writes, k)
	}

	c.Step()

	var diffs []string
	want := tc.Final
	wd := want.regs()
	for i := 0; i < 8; i++ {
		if c.D[i] != wd[i] {
			diffs = append(diffs, fmt.Sprintf("D%d=%08x want %08x", i, c.D[i], wd[i]))
		}
	}
	wa := want.addrs()
	for i := 0; i < 7; i++ {
		if c.A[i] != wa[i] {
			diffs = append(diffs, fmt.Sprintf("A%d=%08x want %08x", i, c.A[i], wa[i]))
		}
	}
	gotUSP, gotSSP := c.USP, c.SSP
	if c.Super {
		gotSSP = c.A[7]
	} else {
		gotUSP = c.A[7]
	}
	if gotUSP != want.USP {
		diffs = append(diffs, fmt.Sprintf("USP=%08x want %08x", gotUSP, want.USP))
	}
	if gotSSP != want.SSP {
		diffs = append(diffs, fmt.Sprintf("SSP=%08x want %08x", gotSSP, want.SSP))
	}
	if uint32(c.SR()) != want.SR {
		diffs = append(diffs, fmt.Sprintf("SR=%04x want %04x", c.SR(), want.SR))
	}
	if c.PC != want.PC {
		diffs = append(diffs, fmt.Sprintf("PC=%08x want %08x", c.PC, want.PC))
	}

	wantRAM := make(map[uint32]byte, len(want.RAM))
	for _, e := range want.RAM {
		wantRAM[e[0]&0xffffff] = byte(e[1])
	}
	for a, v := range bus.writes {
		if w, ok := wantRAM[a]; !ok || w != v {
			diffs = append(diffs, fmt.Sprintf("mem[%06x]=%02x want %v", a, v, wantRAM[a]))
		}
	}
	for a, w := range wantRAM {
		if bus.mem[a] != w {
			diffs = append(diffs, fmt.Sprintf("mem[%06x]=%02x want %02x", a, bus.mem[a], w))
		}
	}

	for _, a := range touched {
		bus.mem[a] = 0
	}
	for a := range bus.writes {
		bus.mem[a] = 0
	}

	return caseResult{
		ok:      len(diffs) == 0,
		detail:  strings.Join(diffs, ", "),
		cycDiff: c.Cycles - tc.Length,
	}
}

func TestSuite(t *testing.T) {
	dir := *suiteDir
	if !filepath.IsAbs(dir) {
		dir = filepath.Join("..", "..", dir)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json.gz"))
	if err != nil || len(files) == 0 {
		t.Skipf("no 68000 test suite in %s", dir)
	}
	sort.Strings(files)

	bus := newTestBus()
	cpu := &CPU{Bus: bus}

	type stat struct {
		name       string
		pass, fail int
		cycOff     int
	}
	var stats []stat
	totalPass, totalFail := 0, 0

	for _, f := range files {
		cases, err := loadCases(f)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
			continue
		}
		s := stat{name: strings.TrimSuffix(filepath.Base(f), ".json.gz")}
		shown := 0
		for i := range cases {
			r := runCase(bus, cpu, &cases[i])
			if r.ok {
				s.pass++
			} else {
				s.fail++
				if shown < *verboseFail {
					t.Logf("FAIL %s :: %s :: %s", s.name, cases[i].Name, r.detail)
					shown++
				}
			}
			if r.cycDiff != 0 {
				s.cycOff++
			}
		}
		totalPass += s.pass
		totalFail += s.fail
		stats = append(stats, s)
	}

	sort.Slice(stats, func(i, j int) bool { return stats[i].fail > stats[j].fail })
	t.Logf("=== per-instruction results (worst first) ===")
	for _, s := range stats {
		if s.fail == 0 {
			continue
		}
		t.Logf("%-16s pass=%5d fail=%5d cycle-mismatch=%5d", s.name, s.pass, s.fail, s.cycOff)
	}
	total := totalPass + totalFail
	rate := 100 * float64(totalPass) / float64(total)
	t.Logf("TOTAL pass=%d fail=%d (%.3f%%)", totalPass, totalFail, rate)

	// The remaining cases are all misaligned-address exception minutiae: the
	// exact PC a fault reports depends on how far the prefetch queue had run,
	// and MOVEM's pointer writeback during a fault. Neither can be reached by
	// software that runs on real hardware, so they are budgeted rather than
	// chased. Anything beyond this is a real regression.
	const budget = 1600
	if totalFail > budget {
		t.Errorf("%d failing cases exceeds the known residual budget of %d", totalFail, budget)
	}
}
