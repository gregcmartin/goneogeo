package neogeo

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

var (
	cartFlag  = flag.String("cart", "", "cartridge zip to boot")
	biosFlag  = flag.String("bios", "", "bios zip")
	framesArg = flag.Int("frames", 600, "frames to run")
	shotDir   = flag.String("shots", "", "directory to write screenshots into")
	shotAt    = flag.String("shotat", "", "comma separated frame numbers to capture")
)

// TestBoot runs a cartridge headless and reports what the video hardware
// produced, so the whole pipeline can be checked without a window.
func TestBoot(t *testing.T) {
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	set, err := romset.Open(*cartFlag)
	if err != nil {
		t.Fatal(err)
	}
	bios, err := romset.LoadBIOS(*cartFlag, *biosFlag, "", nil)
	if err != nil {
		t.Fatalf("bios: %v", err)
	}
	sys, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("booting %s", set.Game.Desc)

	shots := map[int]bool{}
	if *shotAt != "" {
		var n int
		for _, part := range splitCommas(*shotAt) {
			fmt.Sscanf(part, "%d", &n)
			shots[n] = true
		}
	}

	for f := 0; f < *framesArg; f++ {
		sys.RunFrame()
		if shots[f+1] && *shotDir != "" {
			writePNG(t, sys, fmt.Sprintf("%s/frame%04d.png", *shotDir, f+1))
		}
	}

	t.Logf("after %d frames: PC=%06x SR=%04x A7=%08x", *framesArg, sys.CPU.PC, sys.CPU.SR(), sys.CPU.A[7])
	t.Logf("Z80 PC=%04x  irq1=%v irq2=%v irq3=%v", sys.Z80.PC, sys.irq1Pending, sys.irq2Pending, sys.irq3Pending)
	t.Logf("video: fixSource=%v paletteBank=%d autoAnim=%d",
		sys.Video.FixedLayerSource, sys.Video.paletteBank, sys.Video.autoAnimCounter)

	// Summarise the frame so a failure is obvious without opening an image.
	counts := map[uint32]int{}
	fr := sys.Frame()
	for i := 0; i < len(fr); i += 4 {
		c := uint32(fr[i])<<16 | uint32(fr[i+1])<<8 | uint32(fr[i+2])
		counts[c]++
	}
	t.Logf("distinct colours on screen: %d", len(counts))
	if len(counts) <= 1 {
		for c, n := range counts {
			t.Logf("  uniform colour %06x (%d px)", c, n)
		}
	}
	if *shotDir != "" {
		writePNG(t, sys, fmt.Sprintf("%s/final.png", *shotDir))
	}
}

func splitCommas(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ',' {
			out = append(out, cur)
			cur = ""
		} else {
			cur += string(r)
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func writePNG(t *testing.T, sys *System, path string) {
	img := image.NewRGBA(image.Rect(0, 0, ScreenWidth, ScreenHeight))
	fr := sys.Frame()
	for y := 0; y < ScreenHeight; y++ {
		for x := 0; x < ScreenWidth; x++ {
			i := (y*ScreenWidth + x) * 4
			img.Set(x, y, color.RGBA{fr[i], fr[i+1], fr[i+2], 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", path)
}
