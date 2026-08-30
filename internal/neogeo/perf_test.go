package neogeo

import (
	"testing"
	"time"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

// TestThroughput measures how much faster than real time the whole system
// runs, which is the headroom available on slower machines.
func TestThroughput(t *testing.T) {
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	set, err := romset.Open(*cartFlag)
	if err != nil {
		t.Fatal(err)
	}
	bios, err := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
	if err != nil && len(bios.Main) == 0 {
		t.Fatal(err)
	}
	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}
	// Warm up past the BIOS so the measurement covers real gameplay load.
	for f := 0; f < 1200; f++ {
		sys.RunFrame()
	}

	buf := make([]int16, 4096)
	const n = 3000
	start := time.Now()
	for f := 0; f < n; f++ {
		sys.RunFrame()
		for sys.YM.ReadSamples(buf) > 0 {
		}
	}
	el := time.Since(start)
	fps := float64(n) / el.Seconds()
	t.Logf("%d frames in %v", n, el.Round(time.Millisecond))
	t.Logf("%.0f fps  =  %.1fx real time (Neo Geo runs at 59.19Hz)", fps, fps/59.185)
	t.Logf("%.2f ms per frame (budget is 16.9ms)", 1000/fps)
}
