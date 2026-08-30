package m68k

import (
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

var dumpName = flag.String("dump", "", "comma separated instruction files to dump failures for")
var dumpN = flag.Int("dumpn", 3, "failures to dump per file")

// TestDump prints full before/after state for failing cases, which is how the
// remaining conformance gaps get diagnosed.
func TestDump(t *testing.T) {
	if *dumpName == "" {
		t.Skip("no -dump given")
	}
	dir := *suiteDir
	if !filepath.IsAbs(dir) {
		dir = filepath.Join("..", "..", dir)
	}
	bus := newTestBus()
	cpu := &CPU{Bus: bus}

	for _, want := range strings.Split(*dumpName, ",") {
		files, _ := filepath.Glob(filepath.Join(dir, want+".json.gz"))
		for _, f := range files {
			cases, err := loadCases(f)
			if err != nil {
				t.Fatal(err)
			}
			shown := 0
			for i := range cases {
				tc := &cases[i]
				// snapshot expectations before runCase clears memory
				r := runCase(bus, cpu, tc)
				if r.ok || shown >= *dumpN {
					continue
				}
				shown++
				in, fin := tc.Initial, tc.Final
				t.Logf("---- %s :: %s", filepath.Base(f), tc.Name)
				t.Logf("  init D=%08x %08x %08x %08x %08x %08x %08x %08x",
					in.D0, in.D1, in.D2, in.D3, in.D4, in.D5, in.D6, in.D7)
				t.Logf("  init A=%08x %08x %08x %08x %08x %08x %08x usp=%08x ssp=%08x",
					in.A0, in.A1, in.A2, in.A3, in.A4, in.A5, in.A6, in.USP, in.SSP)
				t.Logf("  init SR=%04x PC=%08x prefetch=%v", in.SR, in.PC, in.Prefetch)
				t.Logf("  init RAM=%v", ramStr(in.RAM))
				t.Logf("  want D=%08x %08x %08x %08x %08x %08x %08x %08x",
					fin.D0, fin.D1, fin.D2, fin.D3, fin.D4, fin.D5, fin.D6, fin.D7)
				t.Logf("  want A=%08x %08x %08x %08x %08x %08x %08x usp=%08x ssp=%08x",
					fin.A0, fin.A1, fin.A2, fin.A3, fin.A4, fin.A5, fin.A6, fin.USP, fin.SSP)
				t.Logf("  want SR=%04x PC=%08x cycles=%d", fin.SR, fin.PC, tc.Length)
				t.Logf("  want RAM=%v", ramStr(fin.RAM))
				t.Logf("  DIFF %s", r.detail)
				t.Logf("  gotcycles=%d", cpu.Cycles)
			}
		}
	}
}

func ramStr(r [][2]uint32) string {
	var b strings.Builder
	for _, e := range r {
		fmt.Fprintf(&b, "[%06x]=%02x ", e[0], e[1])
	}
	return b.String()
}
