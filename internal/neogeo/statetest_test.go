package neogeo

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

var saveAt = flag.Int("saveat", 0, "frame to take the save state at (0 = default)")

// TestSaveStateDeterminism is the test that matters for save states: after
// restoring, the machine must produce byte-identical video and audio to the
// run it was captured from. Anything left out of the snapshot shows up here.
func TestSaveStateDeterminism(t *testing.T) {
	if *cartFlag == "" {
		t.Skip("no -cart given")
	}
	build := func() *System {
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
		return sys
	}

	// Hash the video and audio a run produces, so a divergence anywhere in
	// the machine turns into a different digest.
	run := func(sys *System, frames int) string {
		h := sha256.New()
		buf := make([]int16, 4096)
		for f := 0; f < frames; f++ {
			sys.RunFrame()
			h.Write(sys.Frame())
			for {
				n := sys.YM.ReadSamples(buf)
				if n == 0 {
					break
				}
				for _, v := range buf[:n] {
					h.Write([]byte{byte(v), byte(v >> 8)})
				}
			}
		}
		return hex.EncodeToString(h.Sum(nil))[:32]
	}

	warmupFlag := 1500
	if *saveAt > 0 {
		warmupFlag = *saveAt
	}
	warmup := warmupFlag
	const compare = 400

	sys := build()
	for f := 0; f < warmup; f++ {
		sys.RunFrame()
	}
	blob, err := sys.SaveStateBytes("test")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("state size: %.1f KB (gzipped)", float64(len(blob))/1024)

	want := run(sys, compare)
	t.Logf("original run  : %s", want)

	// Restore into the same machine and replay.
	if err := sys.LoadStateBytes(blob); err != nil {
		t.Fatal(err)
	}
	got := run(sys, compare)
	t.Logf("after restore : %s", got)
	if got != want {
		t.Errorf("restored machine diverged from the original run")
	}

	// Restore into a freshly built machine, which is what loading a state
	// from disk actually does.
	fresh := build()
	if err := fresh.LoadStateBytes(blob); err != nil {
		t.Fatal(err)
	}
	got2 := run(fresh, compare)
	t.Logf("fresh machine : %s", got2)
	if got2 != want {
		t.Errorf("state loaded into a fresh machine diverged")
	}
}
