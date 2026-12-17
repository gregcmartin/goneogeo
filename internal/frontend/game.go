// Package frontend hosts the window, input, audio output and the on-screen
// overlay.
package frontend

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/gregcmartin/goneogeo/internal/appdata"
	"github.com/gregcmartin/goneogeo/internal/neogeo"
)

// audioSampleRate is the playback rate; the chip's native rate is resampled.
const audioSampleRate = 48000

// Options configures a session.
type Options struct {
	Title  string // human readable game name
	Game   string // set name, used for state and nvram file names
	Config appdata.Config
}

// Game drives the emulated system from Ebitengine's update loop.
type Game struct {
	sys  *neogeo.System
	opt  Options
	cfg  appdata.Config
	keys *bindings

	display             display
	browser             *stateBrowser
	waitForEnterRelease bool
	undo                *neogeo.State
	resumePath          string
	resumeCheck         time.Time
	writing             chan error
	changed             bool // machine advanced since the last automatic checkpoint
	step                bool

	audioCtx    *audio.Context
	player      *audio.Player
	source      *audioSource
	audioFailed error

	padIDs []ebiten.GamepadID

	paused   bool
	showInfo bool
	slot     int
	frames   int64
	started  time.Time

	// osd is a transient message with the time it expires.
	osd       string
	osdExpiry time.Time

	dirty bool // config changed and should be written on exit

	nvramHash  uint64
	nvramCheck time.Time
}

// NewGame wraps a built system in a window.
func NewGame(sys *neogeo.System, opt Options) (*Game, []string) {
	cfg := opt.Config
	if !appdata.ValidUpscale(cfg.Upscale) {
		cfg.Upscale = appdata.Default().Upscale
	}
	keys, problems := newBindings(cfg.Keys)
	g := &Game{
		sys: sys, opt: opt, cfg: cfg, keys: keys,
		slot:    1,
		started: time.Now(),
	}
	shader, err := ebiten.NewShader(scaleSource)
	if err != nil {
		problems = append(problems, fmt.Sprintf("upscaling unavailable: %v", err))
		g.cfg.Upscale = 1
	}
	g.display.shader = shader
	if sys.YM != nil {
		g.audioCtx = audio.NewContext(audioSampleRate)
		g.source = newAudioSource(sys.YM.SampleRate(), audioSampleRate)
		g.source.SetVolume(cfg.Volume, cfg.Muted)
		p, err := g.audioCtx.NewPlayer(g.source)
		if err != nil {
			g.audioFailed = err
		} else {
			p.SetBufferSize(50 * time.Millisecond)
			g.player = p
			p.Play()
		}
	}
	if err := LoadNVRAM(sys, opt.Game); err != nil {
		fmt.Fprintln(os.Stderr, "goneo: could not read cartridge memory:", err)
	}
	g.nvramHash = fnv1a(sys.SRAM[:])
	g.nvramCheck = time.Now()
	g.startResume()
	return g, problems
}

// note posts a message to the on-screen overlay.
func (g *Game) note(format string, args ...any) {
	g.osd = fmt.Sprintf(format, args...)
	g.osdExpiry = time.Now().Add(2 * time.Second)
}

// Update advances emulation only when the player is in control.
func (g *Game) Update() error {
	now := time.Now()
	g.checkpoint(now)
	if now.Sub(g.nvramCheck) > 10*time.Second {
		g.nvramCheck = now
		g.syncNVRAM()
	}
	if g.browser != nil {
		g.updateBrowser()
		return nil
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		return ebiten.Termination
	}
	// Enter also maps to Start. A held menu key must not immediately
	// start or pause the game after restoring a slot.
	if g.waitForEnterRelease {
		if ebiten.IsKeyPressed(ebiten.KeyEnter) {
			return nil
		}
		g.waitForEnterRelease = false
	}
	g.handleHotkeys()
	if g.browser != nil || (g.paused && !g.step) {
		return nil
	}
	g.sys.P1, g.sys.P2, g.sys.StartSel, g.sys.Status = g.readControls()
	g.advance(!g.paused && ebiten.IsKeyPressed(ebiten.KeyTab))
	g.step = false
	return nil
}

func (g *Game) advance(fast bool) {
	if fast {
		for i := 0; i < 3; i++ {
			g.sys.SkipFrame()
		}
		g.frames += 3
	}
	g.sys.RunFrame()
	g.frames++
	g.changed = true
	g.display.cached = nil
	if fast || g.paused {
		g.flushAudio()
	} else if g.source != nil {
		g.source.enqueue(g.sys.YM)
	}
}

func (g *Game) flushAudio() {
	if g.sys.YM != nil {
		g.sys.YM.DiscardSamples()
	}
	if g.source != nil {
		g.source.reset()
	}
}

func (g *Game) handleHotkeys() {
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyP):
		g.paused = !g.paused
		if g.paused {
			g.flushAudio()
			g.osd = ""
		} else {
			g.note("resumed")
		}
	case inpututil.IsKeyJustPressed(ebiten.KeyF1):
		g.showInfo = !g.showInfo
	case inpututil.IsKeyJustPressed(ebiten.KeyF3):
		g.sys.Reset()
		g.flushAudio()
		g.changed = true
		g.note("reset")
	case inpututil.IsKeyJustPressed(ebiten.KeyF5):
		g.saveState()
	case inpututil.IsKeyJustPressed(ebiten.KeyF6):
		g.cycleUpscale()
	case inpututil.IsKeyJustPressed(ebiten.KeyF7):
		g.paused, g.step = true, true
	case inpututil.IsKeyJustPressed(ebiten.KeyF9):
		g.undoLoad()
	case inpututil.IsKeyJustPressed(ebiten.KeyF10):
		g.openBrowser()
	case inpututil.IsKeyJustPressed(ebiten.KeyF8):
		g.loadState()
	case inpututil.IsKeyJustPressed(ebiten.KeyBracketLeft):
		g.slot = (g.slot+7)%9 + 1
		g.note("save slot %d", g.slot)
	case inpututil.IsKeyJustPressed(ebiten.KeyBracketRight):
		g.slot = g.slot%9 + 1
		g.note("save slot %d", g.slot)
	case inpututil.IsKeyJustPressed(ebiten.KeyF11):
		ebiten.SetFullscreen(!ebiten.IsFullscreen())
		g.cfg.Fullscreen = ebiten.IsFullscreen()
		g.dirty = true
	case inpututil.IsKeyJustPressed(ebiten.KeyF12):
		g.screenshot()
	case inpututil.IsKeyJustPressed(ebiten.KeyMinus):
		g.setVolume(g.cfg.Volume - 10)
	case inpututil.IsKeyJustPressed(ebiten.KeyEqual):
		g.setVolume(g.cfg.Volume + 10)
	case inpututil.IsKeyJustPressed(ebiten.KeyM):
		g.cfg.Muted = !g.cfg.Muted
		g.applyVolume()
		if g.cfg.Muted {
			g.note("muted")
		} else {
			g.note("volume %d%%", g.cfg.Volume)
		}
	}
}

func (g *Game) setVolume(v int) {
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	g.cfg.Volume = v
	g.cfg.Muted = false
	g.applyVolume()
	g.note("volume %d%%", v)
}

func (g *Game) applyVolume() {
	if g.source != nil {
		g.source.SetVolume(g.cfg.Volume, g.cfg.Muted)
	}
	g.dirty = true
}

// --- cartridge memory -----------------------------------------------------

// LoadNVRAM restores the MVS backup RAM a previous session left behind. A
// missing file is a normal first run. Report truncated files to the user.
func LoadNVRAM(sys *neogeo.System, game string) error {
	path, err := appdata.NVRAMPath(game)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if len(b) != len(sys.SRAM) {
		return fmt.Errorf("%s is %d bytes, expected %d", path, len(b), len(sys.SRAM))
	}
	copy(sys.SRAM[:], b)
	return nil
}

// SaveNVRAM writes the backup RAM out so high scores and soft-DIP settings
// survive. Only write blank memory if replacing a previous save.
func SaveNVRAM(sys *neogeo.System, game string) error {
	path, err := appdata.NVRAMPath(game)
	if err != nil {
		return err
	}
	if sys.SRAM == [0x10000]byte{} {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return nil
		}
	}
	return appdata.AtomicWrite(path, func(w io.Writer) error {
		_, err := w.Write(sys.SRAM[:])
		return err
	})
}

func (g *Game) syncNVRAM() {
	h := fnv1a(g.sys.SRAM[:])
	if h == g.nvramHash {
		return
	}
	if err := SaveNVRAM(g.sys, g.opt.Game); err != nil {
		fmt.Fprintln(os.Stderr, "goneo: could not save cartridge memory:", err)
		return // retry on the next check
	}
	g.nvramHash = h
}

// fnv1a is a cheap 64-bit hash, used only to notice SRAM changes.
func fnv1a(b []byte) uint64 {
	h := uint64(14695981039346656037)
	for _, c := range b {
		h ^= uint64(c)
		h *= 1099511628211
	}
	return h
}

// Draw blits the emulated frame or the state browser.
func (g *Game) Draw(dst *ebiten.Image) {
	if g.browser != nil {
		g.drawBrowser(dst)
		return
	}
	g.drawFrame(dst)
	var lines []string
	if g.showInfo {
		lines = g.statusLines()
	}
	if g.paused {
		lines = append(lines, "PAUSED   P play   F7 step   F10 saves")
	}
	if time.Now().Before(g.osdExpiry) && g.osd != "" {
		lines = append(lines, g.osd)
	}
	if len(lines) > 0 {
		debugPrint(dst, strings.Join(lines, "\n"))
	}
}

func (g *Game) statusLines() []string {
	elapsed := time.Since(g.started).Seconds()
	out := []string{
		g.opt.Title,
		fmt.Sprintf("%s  %dx%d   F6 change   F10 saves", g.filterName(), neogeo.ScreenWidth*g.cfg.Upscale, neogeo.ScreenHeight*g.cfg.Upscale),
		fmt.Sprintf("%.1f fps emulated  %.1f drawn  slot %d  vol %s",
			float64(g.frames)/elapsed, ebiten.ActualFPS(), g.slot, g.volumeText()),
	}
	if g.audioFailed != nil {
		out = append(out, "audio unavailable: "+g.audioFailed.Error())
	}
	return out
}

func (g *Game) volumeText() string {
	if g.cfg.Muted {
		return "muted"
	}
	return fmt.Sprintf("%d%%", g.cfg.Volume)
}

// Layout reports the logical screen size; the window may be any size.
func (g *Game) Layout(outsideWidth, outsideHeight int) (int, int) {
	// Keep high-resolution output on Retina displays instead of scaling
	// it back down to the window's logical points first.
	scale := ebiten.Monitor().DeviceScaleFactor()
	return max(1, int(float64(outsideWidth)*scale+0.5)), max(1, int(float64(outsideHeight)*scale+0.5))
}

// Shutdown persists anything that should outlive the session.
func (g *Game) Shutdown() {
	if g.player != nil {
		g.player.Close()
	}
	if err := g.finishResume(); err != nil {
		fmt.Fprintln(os.Stderr, "goneo: could not save resume state:", err)
	}
	g.syncNVRAM()
	if g.dirty {
		if err := g.saveSettings(); err != nil {
			fmt.Fprintln(os.Stderr, "goneo: could not save settings:", err)
		}
	}
}

// Only persist settings changed with hotkeys. A one-off -resume=false
// or -bios must not become permanent when adjusting the volume.
func (g *Game) saveSettings() error {
	c, err := appdata.Load()
	if err != nil {
		return err
	}
	initial := g.opt.Config
	if g.cfg.Fullscreen != initial.Fullscreen {
		c.Fullscreen = g.cfg.Fullscreen
	}
	if g.cfg.Upscale != initial.Upscale && g.display.shader != nil {
		c.Upscale = g.cfg.Upscale
	}
	if g.cfg.Volume != initial.Volume || g.cfg.Muted != initial.Muted {
		c.Volume, c.Muted = g.cfg.Volume, g.cfg.Muted
	}
	return c.Save()
}

// Run opens the window and blocks until it closes.
func Run(sys *neogeo.System, opt Options) error {
	g, problems := NewGame(sys, opt)
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, "goneo: config:", p)
	}
	defer g.Shutdown()

	scale := opt.Config.Scale
	if scale < 1 {
		scale = 3
	}
	ebiten.SetWindowSize(neogeo.ScreenWidth*scale, neogeo.ScreenHeight*scale)
	ebiten.SetWindowTitle("goneo - " + opt.Title)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetFullscreen(opt.Config.Fullscreen)
	ebiten.SetTPS(60)

	err := ebiten.RunGame(g)
	if err == ebiten.Termination {
		return nil
	}
	return err
}

// Bindings renders the active key bindings, for the -keys listing.
func Bindings(cfg appdata.Config) string {
	b, _ := newBindings(cfg.Keys)
	return b.Describe()
}
