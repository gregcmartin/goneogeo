package neogeo

import (
	"math"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

// TestAudio boots a cartridge and measures the sound the chip produces.
func TestAudio(t *testing.T) {
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	set, _ := romset.Open(*cartFlag)
	bios, _ := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}

	buf := make([]int16, 8192)
	var peak int32
	var energy float64
	var total int
	for f := 0; f < *framesArg; f++ {
		sys.RunFrame()
		for {
			n := sys.YM.ReadSamples(buf)
			if n == 0 {
				break
			}
			for i := 0; i < n; i++ {
				v := int32(buf[i])
				if v < 0 {
					v = -v
				}
				if v > peak {
					peak = v
				}
				energy += float64(buf[i]) * float64(buf[i])
			}
			total += n
		}
	}
	rms := 0.0
	if total > 0 {
		rms = math.Sqrt(energy / float64(total))
	}
	t.Logf("sample rate %d Hz, %d samples over %d frames", sys.YM.SampleRate(), total, *framesArg)
	t.Logf("peak amplitude %d, rms %.1f", peak, rms)
	expected := sys.YM.SampleRate() * *framesArg / 60
	if total/2 < expected*8/10 || total/2 > expected*12/10 {
		t.Errorf("produced %d frames, expected roughly %d", total/2, expected)
	}
	if peak == 0 {
		t.Errorf("chip produced silence")
	}
}
