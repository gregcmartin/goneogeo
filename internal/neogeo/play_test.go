package neogeo

import (
	"flag"
	"fmt"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

var script = flag.String("script", "", "input script: frame:keys,frame:keys where keys are coin,start,up,down,left,right,a,b,c,d")

// TestPlay boots a cartridge and drives the controls from a script, so
// gameplay past the attract screen can be verified without a window.
func TestPlay(t *testing.T) {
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

	type event struct {
		frame int
		keys  []string
	}
	var events []event
	for _, part := range splitCommas(*script) {
		var f int
		var keys string
		if _, err := fmt.Sscanf(part, "%d:%s", &f, &keys); err != nil {
			continue
		}
		events = append(events, event{f, splitPipes(keys)})
	}

	held := map[string]bool{}
	for f := 0; f < *framesArg; f++ {
		for _, e := range events {
			if e.frame == f {
				for _, k := range e.keys {
					held[k] = !held[k]
				}
			}
		}
		sys.P1, sys.P2 = 0xff, 0xff
		sys.StartSel, sys.Status = 0xff, 0xff
		for k, on := range held {
			if !on {
				continue
			}
			switch k {
			case "coin":
				sys.Status &^= CoinP1
			case "start":
				sys.StartSel &^= StartP1
			case "up":
				sys.P1 &^= InUp
			case "down":
				sys.P1 &^= InDown
			case "left":
				sys.P1 &^= InLeft
			case "right":
				sys.P1 &^= InRight
			case "a":
				sys.P1 &^= InA
			case "b":
				sys.P1 &^= InB
			case "c":
				sys.P1 &^= InC
			case "d":
				sys.P1 &^= InD
			}
		}
		sys.RunFrame()
		if *shotDir != "" && shouldShoot(f+1) {
			writePNG(t, sys, fmt.Sprintf("%s/play%04d.png", *shotDir, f+1))
		}
	}
	t.Logf("after %d frames: PC=%06x", *framesArg, sys.CPU.PC)

	// The fix layer is the game's own text output, so it reports the state
	// far more reliably than looking at a screenshot.
	t.Logf("fix layer:")
	for row := 0; row < 32; row++ {
		line := ""
		for col := 0; col < 40; col++ {
			line += string(glyph(sys.Video.VRAM[0x7000+col*32+row] & 0x0fff))
		}
		if len(line) != 0 && line != stringsRepeat(".", 40) {
			t.Logf("  %2d |%s|", row, line)
		}
	}
}

func stringsRepeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

func shouldShoot(f int) bool {
	for _, part := range splitCommas(*shotAt) {
		var n int
		fmt.Sscanf(part, "%d", &n)
		if n == f {
			return true
		}
	}
	return false
}

func splitPipes(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == '|' {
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
