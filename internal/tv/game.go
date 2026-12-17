// Package tv runs one cartridge on Android's emulation thread. Android owns
// the display and audio buffers. No Java pointer survives a frame.
package tv

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/gregcmartin/goneogeo/internal/neogeo"
	"github.com/gregcmartin/goneogeo/internal/session"
)

const (
	VideoBytes = neogeo.ScreenWidth * neogeo.ScreenHeight * 4
	AudioBytes = session.AudioRate / 60 * 4 // stereo PCM16
	start      = 1 << 8
	coin       = 1 << 9
	selectKey  = 1 << 10
)

type Game struct {
	sys                   *neogeo.System
	saves                 *session.Saves
	audio                 *session.AudioSource
	openBIOS, baja        bool
	gas, wasOK, titleHeld bool
}

// Open can return a playable game and a non-fatal storage warning.
func Open(path string, baja bool) (*Game, error) {
	set, bios, _, err := session.Open(path, "", "")
	if err != nil {
		return nil, err
	}
	sys, err := neogeo.Build(set, bios, neogeo.Config{})
	if err != nil {
		return nil, err
	}
	name := set.Game.Name
	// The homebrew shares a layout with neodrift. Isolate their manual slots.
	if baja {
		name = "baja-tour"
	}
	saves, warn := session.NewSaves(sys, name)
	g := &Game{
		sys: sys, saves: saves, openBIOS: bios.Tag == "open", baja: baja,
		audio: session.NewAudioSource(sys.YM.SampleRate(), session.AudioRate),
	}
	resumed, err := saves.Resume()
	if err != nil {
		warn = errors.Join(warn, fmt.Errorf("resume disabled, checkpoint preserved: %w", err))
	}
	if !resumed {
		g.boot()
	}
	return g, warn
}

// Select Run Game on the bundled NeoOpenBIOS menu. Never synthesize
// button presses after a restore or when using a different BIOS.
func (g *Game) boot() {
	if g.openBIOS {
		g.inputs(0, 0)
		for f := 0; f < 92; f++ {
			if f == 90 {
				g.sys.P1 &^= neogeo.InA
			}
			g.sys.SkipFrame()
			g.sys.YM.DiscardSamples()
		}
		g.inputs(0, 0)
	}
	g.saves.Changed()
}

func (g *Game) inputs(p1, p2 int) {
	g.sys.P1, g.sys.P2 = ^byte(p1), ^byte(p2)
	g.sys.StartSel, g.sys.Status = 0xff, 0xff
	if p1&start != 0 {
		g.sys.StartSel &^= neogeo.StartP1
	}
	if p2&start != 0 {
		g.sys.StartSel &^= neogeo.StartP2
	}
	if p1&selectKey != 0 {
		g.sys.StartSel &^= neogeo.SelectP1
	}
	if p2&selectKey != 0 {
		g.sys.StartSel &^= neogeo.SelectP2
	}
	if p1&coin != 0 {
		g.sys.Status &^= neogeo.CoinP1
	}
	if p2&coin != 0 {
		g.sys.Status &^= neogeo.CoinP2
	}
}

// A TV remote can't reliably hold OK and a direction at the same time.
// Use Baja's published 64-byte telemetry v1 to latch gas only while driving.
// The regular pad always has direct access to all arcade buttons.
func (g *Game) remote(keys int) int {
	ram := &g.sys.RAM
	if !g.baja || string(ram[0x40:0x44]) != "BAJA" || ram[0x76] != 1 || ram[0x77] != 64 {
		return keys
	}
	ok := keys&neogeo.InA != 0
	tap := ok && !g.wasOK
	g.wasOK = ok
	phase := ram[0x78]
	// One long OK press must not start the game and confirm the course.
	if !ok {
		g.titleHeld = false
	}
	if phase == 1 && ok {
		g.titleHeld = true
	}
	if g.titleHeld {
		return keys&^neogeo.InA | start
	}
	if phase != 3 && phase != 4 {
		g.gas = false
		return keys
	}
	if tap {
		g.gas = !g.gas
	}
	keys &^= neogeo.InA
	if g.gas {
		keys |= neogeo.InA
	}
	if keys&neogeo.InDown != 0 {
		keys |= neogeo.InB
	}
	if keys&neogeo.InUp != 0 {
		keys |= neogeo.InC
	}
	return keys
}

func (g *Game) Step(p1, p2, remote int, pixels, pcm []byte) error {
	if len(pixels) != VideoBytes || len(pcm) != AudioBytes {
		return errors.New("invalid output buffers")
	}
	g.inputs(p1|g.remote(remote), p2)
	g.sys.RunFrame()
	copy(pixels, g.sys.Frame())
	g.audio.Enqueue(g.sys.YM)
	g.audio.Read(pcm)
	g.saves.Changed()
	return g.saves.Tick(time.Now())
}

func (g *Game) Pause() error {
	g.sys.YM.DiscardSamples()
	g.audio.Reset()
	g.gas, g.wasOK, g.titleHeld = false, false, false
	return g.saves.Flush()
}

func (g *Game) Reset() {
	g.sys.Reset()
	g.boot()
}

func (g *Game) Save(slot int) error { return g.saves.Save(slot) }

func (g *Game) Load(slot int) error {
	st, err := g.saves.Slot(slot)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("slot %d is empty", slot)
	}
	if err != nil {
		return err
	}
	if err = g.sys.Restore(st); err != nil {
		return err
	}
	g.saves.Changed()
	return nil
}
