// Package frontend hosts the window, input, audio output and the on-screen
// overlay.
package frontend

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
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

	screen *ebiten.Image
	pix    []byte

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
	keys, problems := newBindings(cfg.Keys)
	g := &Game{
		sys: sys, opt: opt, cfg: cfg, keys: keys,
		screen:  ebiten.NewImage(neogeo.ScreenWidth, neogeo.ScreenHeight),
		pix:     make([]byte, neogeo.ScreenWidth*neogeo.ScreenHeight*4),
		slot:    1,
		started: time.Now(),
	}
	if sys.YM != nil {
		g.audioCtx = audio.NewContext(audioSampleRate)
		g.source = newAudioSource(sys.YM, audioSampleRate)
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
	return g, problems
}

// note posts a message to the on-screen overlay.
func (g *Game) note(format string, args ...any) {
	g.osd = fmt.Sprintf(format, args...)
	g.osdExpiry = time.Now().Add(2 * time.Second)
}

// Update advances the emulation by one frame.
func (g *Game) Update() error {
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		return ebiten.Termination
	}
	g.handleHotkeys()

	if g.paused {
		return nil
	}

	p1, p2, startSel, status := g.readControls()
	g.sys.P1, g.sys.P2 = p1, p2
	g.sys.StartSel, g.sys.Status = startSel, status

	reps := 1
	if ebiten.IsKeyPressed(ebiten.KeyTab) {
		reps = 4
	}
	for i := 0; i < reps; i++ {
		g.sys.RunFrame()
		g.frames++
	}

	// Persist cartridge memory every so often rather than only on a clean
	// exit, so a crash or a force quit does not cost the player their scores.
	if time.Since(g.nvramCheck) > 10*time.Second {
		g.nvramCheck = time.Now()
		if g.nvramChanged() {
			if err := SaveNVRAM(g.sys, g.opt.Game); err != nil {
				fmt.Fprintln(os.Stderr, "goneo: could not save cartridge memory:", err)
			}
		}
	}
	return nil
}

func (g *Game) handleHotkeys() {
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyP):
		g.paused = !g.paused
		if g.paused {
			g.note("paused")
		} else {
			g.note("resumed")
		}
	case inpututil.IsKeyJustPressed(ebiten.KeyF1):
		g.showInfo = !g.showInfo
	case inpututil.IsKeyJustPressed(ebiten.KeyF3):
		g.sys.Reset()
		g.note("reset")
	case inpututil.IsKeyJustPressed(ebiten.KeyF5):
		g.saveState()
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

// --- save states ----------------------------------------------------------

func (g *Game) saveState() {
	path, err := appdata.StatePath(g.opt.Game, g.slot)
	if err != nil {
		g.note("save failed: %v", err)
		return
	}
	var buf bytes.Buffer
	if err := neogeo.WriteState(&buf, g.sys.Snapshot(g.opt.Game)); err != nil {
		g.note("save failed: %v", err)
		return
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		g.note("save failed: %v", err)
		return
	}
	g.note("saved to slot %d", g.slot)
}

func (g *Game) loadState() {
	path, err := appdata.StatePath(g.opt.Game, g.slot)
	if err != nil {
		g.note("load failed: %v", err)
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			g.note("slot %d is empty", g.slot)
		} else {
			g.note("load failed: %v", err)
		}
		return
	}
	st, err := neogeo.ReadState(bytes.NewReader(b))
	if err != nil {
		g.note("load failed: %v", err)
		return
	}
	if st.Game != g.opt.Game {
		g.note("slot %d holds %s, not %s", g.slot, st.Game, g.opt.Game)
		return
	}
	if err := g.sys.Restore(st); err != nil {
		g.note("load failed: %v", err)
		return
	}
	g.note("loaded slot %d", g.slot)
}

// --- cartridge memory -----------------------------------------------------

// LoadNVRAM restores the MVS backup RAM a previous session left behind. A
// missing or wrong-sized file is not an error: the cartridge simply starts
// with blank memory, exactly as it would on a board with a dead battery.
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
// survive. Blank memory is not written, so a cartridge that never touches
// SRAM leaves no file behind.
func SaveNVRAM(sys *neogeo.System, game string) error {
	blank := true
	for _, b := range sys.SRAM {
		if b != 0 {
			blank = false
			break
		}
	}
	if blank {
		return nil
	}
	path, err := appdata.NVRAMPath(game)
	if err != nil {
		return err
	}
	// Write to a temporary file first so a crash mid-write cannot leave a
	// half-written save behind.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, sys.SRAM[:], 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// nvramChanged reports whether the backup RAM differs from the last save.
func (g *Game) nvramChanged() bool {
	h := fnv1a(g.sys.SRAM[:])
	if h == g.nvramHash {
		return false
	}
	g.nvramHash = h
	return true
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

// --- screenshots ----------------------------------------------------------

func (g *Game) screenshot() {
	name := fmt.Sprintf("%s-%s.png", g.opt.Game, time.Now().Format("20060102-150405"))
	path, err := appdata.ScreenshotPath(name)
	if err != nil {
		g.note("screenshot failed: %v", err)
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, neogeo.ScreenWidth, neogeo.ScreenHeight))
	copy(img.Pix, g.sys.Frame())
	// The frame buffer is already RGBA with opaque alpha.
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 0xff
	}
	f, err := os.Create(path)
	if err != nil {
		g.note("screenshot failed: %v", err)
		return
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		g.note("screenshot failed: %v", err)
		return
	}
	g.note("saved %s", name)
}

// --- drawing --------------------------------------------------------------

// Draw blits the emulated frame.
func (g *Game) Draw(dst *ebiten.Image) {
	copy(g.pix, g.sys.Frame())
	g.screen.WritePixels(g.pix)

	sw, sh := dst.Bounds().Dx(), dst.Bounds().Dy()
	scale := minf(float64(sw)/neogeo.ScreenWidth, float64(sh)/neogeo.ScreenHeight)
	if g.cfg.IntegerZoom && scale >= 1 {
		scale = float64(int(scale))
	}
	w := neogeo.ScreenWidth * scale
	h := neogeo.ScreenHeight * scale

	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate((float64(sw)-w)/2, (float64(sh)-h)/2)
	op.Filter = ebiten.FilterNearest
	dst.DrawImage(g.screen, op)

	var lines []string
	if g.showInfo {
		lines = append(lines, g.statusLines()...)
	}
	if g.osd != "" && time.Now().Before(g.osdExpiry) {
		lines = append(lines, g.osd)
	} else if g.osd != "" {
		g.osd = ""
	}
	if len(lines) > 0 {
		msg := ""
		for i, l := range lines {
			if i > 0 {
				msg += "\n"
			}
			msg += l
		}
		debugPrint(dst, msg)
	}
}

func (g *Game) statusLines() []string {
	elapsed := time.Since(g.started).Seconds()
	out := []string{
		g.opt.Title,
		fmt.Sprintf("%.1f fps emulated  %.1f drawn  slot %d  vol %s",
			float64(g.frames)/elapsed, ebiten.ActualFPS(), g.slot, g.volumeText()),
	}
	if g.audioFailed != nil {
		out = append(out, "audio unavailable: "+g.audioFailed.Error())
	}
	if g.paused {
		out = append(out, "PAUSED")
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
	return outsideWidth, outsideHeight
}

// Shutdown persists anything that should outlive the session.
func (g *Game) Shutdown() {
	if err := SaveNVRAM(g.sys, g.opt.Game); err != nil {
		fmt.Fprintln(os.Stderr, "goneo: could not save cartridge memory:", err)
	}
	if g.dirty {
		if err := g.cfg.Save(); err != nil {
			fmt.Fprintln(os.Stderr, "goneo: could not save settings:", err)
		}
	}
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

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
