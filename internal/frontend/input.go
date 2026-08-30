package frontend

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/gregcmartin/goneogeo/internal/neogeo"
)

// Action is one thing a key can be bound to.
type Action string

const (
	P1Up    Action = "p1.up"
	P1Down  Action = "p1.down"
	P1Left  Action = "p1.left"
	P1Right Action = "p1.right"
	P1A     Action = "p1.a"
	P1B     Action = "p1.b"
	P1C     Action = "p1.c"
	P1D     Action = "p1.d"
	P1Start Action = "p1.start"
	P1Sel   Action = "p1.select"
	P1Coin  Action = "p1.coin"

	P2Up    Action = "p2.up"
	P2Down  Action = "p2.down"
	P2Left  Action = "p2.left"
	P2Right Action = "p2.right"
	P2A     Action = "p2.a"
	P2B     Action = "p2.b"
	P2C     Action = "p2.c"
	P2D     Action = "p2.d"
	P2Start Action = "p2.start"
	P2Sel   Action = "p2.select"
	P2Coin  Action = "p2.coin"

	SysService Action = "system.service"
	SysTest    Action = "system.test"
)

// Actions lists every bindable action in a stable order, for -keys and for
// writing a complete default config.
var Actions = []Action{
	P1Up, P1Down, P1Left, P1Right, P1A, P1B, P1C, P1D, P1Start, P1Sel, P1Coin,
	P2Up, P2Down, P2Left, P2Right, P2A, P2B, P2C, P2D, P2Start, P2Sel, P2Coin,
	SysService, SysTest,
}

// defaultKeys is the arcade-style layout goneo ships with.
var defaultKeys = map[Action][]string{
	P1Up: {"ArrowUp"}, P1Down: {"ArrowDown"}, P1Left: {"ArrowLeft"}, P1Right: {"ArrowRight"},
	P1A: {"Z"}, P1B: {"X"}, P1C: {"C"}, P1D: {"V"},
	P1Start: {"Digit1", "Enter"}, P1Sel: {"Digit3"}, P1Coin: {"Digit5", "Backspace"},

	P2Up: {"I"}, P2Down: {"K"}, P2Left: {"J"}, P2Right: {"L"},
	P2A: {"Q"}, P2B: {"W"}, P2C: {"E"}, P2D: {"R"},
	P2Start: {"Digit2"}, P2Sel: {"Digit4"}, P2Coin: {"Digit6"},

	SysService: {"F2"}, SysTest: {"F4"},
}

// keysByName maps Ebitengine's key names to keys, built once at start-up.
var keysByName = func() map[string]ebiten.Key {
	m := make(map[string]ebiten.Key, 128)
	for k := ebiten.Key(0); k <= ebiten.KeyMax; k++ {
		if n := k.String(); n != "" {
			m[strings.ToLower(n)] = k
		}
	}
	return m
}()

// KeyNames lists every name a binding can use.
func KeyNames() []string {
	out := make([]string, 0, len(keysByName))
	for n := range keysByName {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// bindings resolves the configured names to keys once, so the input path
// never does string work.
type bindings struct {
	keys map[Action][]ebiten.Key
}

// newBindings merges user overrides over the defaults, reporting any names it
// could not resolve rather than silently dropping them.
func newBindings(override map[string][]string) (*bindings, []string) {
	b := &bindings{keys: make(map[Action][]ebiten.Key, len(Actions))}
	var problems []string
	for _, a := range Actions {
		names := defaultKeys[a]
		if v, ok := override[string(a)]; ok {
			names = v
		}
		for _, n := range names {
			k, ok := keysByName[strings.ToLower(n)]
			if !ok {
				problems = append(problems, fmt.Sprintf("%s: unknown key %q", a, n))
				continue
			}
			b.keys[a] = append(b.keys[a], k)
		}
	}
	return b, problems
}

func (b *bindings) held(a Action) bool {
	for _, k := range b.keys[a] {
		if ebiten.IsKeyPressed(k) {
			return true
		}
	}
	return false
}

// Describe renders the active bindings for the -keys listing.
func (b *bindings) Describe() string {
	var sb strings.Builder
	for _, a := range Actions {
		var names []string
		for _, k := range b.keys[a] {
			names = append(names, k.String())
		}
		fmt.Fprintf(&sb, "  %-14s %s\n", a, strings.Join(names, " or "))
	}
	return sb.String()
}

// gamepad button mappings for a standard layout.
var padFace = []struct {
	Button ebiten.StandardGamepadButton
	Bit    uint8
}{
	{ebiten.StandardGamepadButtonRightLeft, neogeo.InA},
	{ebiten.StandardGamepadButtonRightBottom, neogeo.InB},
	{ebiten.StandardGamepadButtonRightRight, neogeo.InC},
	{ebiten.StandardGamepadButtonRightTop, neogeo.InD},
}

var padDPad = []struct {
	Button ebiten.StandardGamepadButton
	Bit    uint8
}{
	{ebiten.StandardGamepadButtonLeftTop, neogeo.InUp},
	{ebiten.StandardGamepadButtonLeftBottom, neogeo.InDown},
	{ebiten.StandardGamepadButtonLeftLeft, neogeo.InLeft},
	{ebiten.StandardGamepadButtonLeftRight, neogeo.InRight},
}

// readControls builds the active-low port bytes from keyboard and gamepads.
func (g *Game) readControls() (p1, p2, startSel, status uint8) {
	p1, p2 = 0xff, 0xff
	startSel, status = 0xff, 0xff
	b := g.keys

	set := func(target *uint8, a Action, bit uint8) {
		if b.held(a) {
			*target &^= bit
		}
	}
	set(&p1, P1Up, neogeo.InUp)
	set(&p1, P1Down, neogeo.InDown)
	set(&p1, P1Left, neogeo.InLeft)
	set(&p1, P1Right, neogeo.InRight)
	set(&p1, P1A, neogeo.InA)
	set(&p1, P1B, neogeo.InB)
	set(&p1, P1C, neogeo.InC)
	set(&p1, P1D, neogeo.InD)

	set(&p2, P2Up, neogeo.InUp)
	set(&p2, P2Down, neogeo.InDown)
	set(&p2, P2Left, neogeo.InLeft)
	set(&p2, P2Right, neogeo.InRight)
	set(&p2, P2A, neogeo.InA)
	set(&p2, P2B, neogeo.InB)
	set(&p2, P2C, neogeo.InC)
	set(&p2, P2D, neogeo.InD)

	set(&startSel, P1Start, neogeo.StartP1)
	set(&startSel, P1Sel, neogeo.SelectP1)
	set(&startSel, P2Start, neogeo.StartP2)
	set(&startSel, P2Sel, neogeo.SelectP2)

	set(&status, P1Coin, neogeo.CoinP1)
	set(&status, P2Coin, neogeo.CoinP2)
	set(&status, SysService, neogeo.Service)

	// The first two connected gamepads drive players 1 and 2.
	g.padIDs = ebiten.AppendGamepadIDs(g.padIDs[:0])
	for i, id := range g.padIDs {
		if i > 1 {
			break
		}
		target := &p1
		startBit, coinBit := uint8(neogeo.StartP1), uint8(neogeo.CoinP1)
		if i == 1 {
			target = &p2
			startBit, coinBit = neogeo.StartP2, neogeo.CoinP2
		}
		if ebiten.IsStandardGamepadLayoutAvailable(id) {
			for _, e := range padFace {
				if ebiten.IsStandardGamepadButtonPressed(id, e.Button) {
					*target &^= e.Bit
				}
			}
			for _, e := range padDPad {
				if ebiten.IsStandardGamepadButtonPressed(id, e.Button) {
					*target &^= e.Bit
				}
			}
			const dead = 0.4
			x := ebiten.StandardGamepadAxisValue(id, ebiten.StandardGamepadAxisLeftStickHorizontal)
			y := ebiten.StandardGamepadAxisValue(id, ebiten.StandardGamepadAxisLeftStickVertical)
			if x < -dead {
				*target &^= neogeo.InLeft
			} else if x > dead {
				*target &^= neogeo.InRight
			}
			if y < -dead {
				*target &^= neogeo.InUp
			} else if y > dead {
				*target &^= neogeo.InDown
			}
			if ebiten.IsStandardGamepadButtonPressed(id, ebiten.StandardGamepadButtonCenterRight) {
				startSel &^= startBit
			}
			if ebiten.IsStandardGamepadButtonPressed(id, ebiten.StandardGamepadButtonCenterLeft) {
				status &^= coinBit
			}
		} else {
			for j, bit := range []uint8{neogeo.InA, neogeo.InB, neogeo.InC, neogeo.InD} {
				if ebiten.IsGamepadButtonPressed(id, ebiten.GamepadButton(j)) {
					*target &^= bit
				}
			}
		}
	}
	return
}
