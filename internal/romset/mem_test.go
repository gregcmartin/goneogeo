package romset

import (
	"sort"
	"testing"
)

// TestMemoryFootprint reports the RAM each cartridge will need, since the
// sprite ROM is padded to a power of two for the address mask.
func TestMemoryFootprint(t *testing.T) {
	type row struct {
		name  string
		total uint32
		c     uint32
		cpad  uint32
	}
	var rows []row
	for name, g := range gameDB {
		var r row
		r.name = name
		for _, reg := range g.Regions {
			r.total += reg.Size
			if reg.Kind == "C" {
				r.c = reg.Size
			}
		}
		pad := uint32(1)
		for pad < r.c {
			pad <<= 1
		}
		r.cpad = pad
		r.total = r.total - r.c + pad
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].total > rows[j].total })
	t.Logf("largest cartridges by resident memory:")
	for i := 0; i < 8; i++ {
		r := rows[i]
		t.Logf("  %-12s total %5.1f MB  (sprites %.0f MB -> padded %.0f MB)",
			r.name, float64(r.total)/(1<<20), float64(r.c)/(1<<20), float64(r.cpad)/(1<<20))
	}
	var sum uint32
	waste := 0
	for _, r := range rows {
		sum += r.total
		if r.cpad != r.c {
			waste++
		}
	}
	t.Logf("median-ish: %.1f MB; %d of %d sets need sprite padding",
		float64(rows[len(rows)/2].total)/(1<<20), waste, len(rows))
}
