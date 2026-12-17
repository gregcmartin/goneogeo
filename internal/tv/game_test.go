package tv

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/neogeo"
)

func TestControls(t *testing.T) {
	sys := neogeo.New()
	g := Game{sys: sys, baja: true}
	g.inputs(neogeo.InA|start|coin, neogeo.InRight|selectKey)
	if sys.P1 != 0xef || sys.P2 != 0xf7 || sys.StartSel != 0xf6 || sys.Status != 0xfe {
		t.Fatal("active-low controls")
	}
	copy(sys.RAM[0x40:], "BAJA")
	sys.RAM[0x76], sys.RAM[0x77], sys.RAM[0x78] = 1, 64, 1
	if g.remote(neogeo.InA) != start {
		t.Fatal("remote OK should start at title")
	}
	sys.RAM[0x78] = 2
	if g.remote(neogeo.InA)&neogeo.InA != 0 {
		t.Fatal("held start selected a course")
	}
	g.remote(0)
	if g.remote(neogeo.InA) != neogeo.InA {
		t.Fatal("remote OK should confirm")
	}
	sys.RAM[0x78] = 3
	if g.remote(neogeo.InA) != 0 {
		t.Fatal("held confirm became throttle")
	}
	g.remote(0)
	g.remote(neogeo.InA)
	if g.remote(neogeo.InLeft) != neogeo.InLeft|neogeo.InA {
		t.Fatal("throttle lost on steering")
	}
	if g.remote(neogeo.InA) != 0 {
		t.Fatal("second tap should coast")
	}
	sys.RAM[0x78] = 4
	if g.remote(neogeo.InUp)&neogeo.InC == 0 || g.remote(neogeo.InDown)&neogeo.InB == 0 {
		t.Fatal("remote boost/brake")
	}
	g.baja = false
	if g.remote(neogeo.InUp) != neogeo.InUp {
		t.Fatal("other cartridge changed")
	}
}

// Optional end-to-end check using the user's own build. No game in the repo.
func TestBaja(t *testing.T) {
	path := os.Getenv("BAJA_ROM")
	if path == "" {
		t.Skip("set BAJA_ROM to the homebrew neodrift.zip")
	}
	dir := t.TempDir()
	for _, key := range []string{"HOME", "AppData", "XDG_CONFIG_HOME"} {
		t.Setenv(key, dir)
	}
	open := func() *Game {
		g, err := Open(path, true)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	g := open()
	pixels, pcm := make([]byte, VideoBytes), make([]byte, AudioBytes)
	silent := make([]byte, AudioBytes)
	sound := false
	run := func(remote, n int) {
		for i := 0; i < n; i++ {
			if err := g.Step(0, 0, remote, pixels, pcm); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(pcm, silent) {
				sound = true
			}
		}
	}
	phase := func(want byte) {
		for i := 0; i < 600; i++ {
			if g.sys.RAM[0x78] == want {
				return
			}
			run(0, 1)
		}
		t.Fatalf("phase %d, want %d", g.sys.RAM[0x78], want)
	}
	tap := func() { run(neogeo.InA, 6); run(0, 12) }
	phase(1)
	tap()
	phase(2)
	tap()
	phase(3)
	phase(4)
	tap()
	run(0, 120)
	if !sound || binary.BigEndian.Uint32(g.sys.RAM[0x50:]) == 0 {
		t.Fatal("no sound or movement")
	}
	if err := g.Save(1); err != nil {
		t.Fatal(err)
	}
	saved := bytes.Clone(pixels)
	run(neogeo.InLeft, 20)
	if err := g.Pause(); err != nil {
		t.Fatal(err)
	}
	g = open()
	if !bytes.Equal(g.sys.Frame(), pixels) {
		t.Fatal("resume frame differs")
	}
	if err := g.Load(1); err != nil || !bytes.Equal(g.sys.Frame(), saved) {
		t.Fatal("manual save did not restore", err)
	}
}
