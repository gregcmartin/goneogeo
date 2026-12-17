package frontend

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/appdata"
	"github.com/gregcmartin/goneogeo/internal/neogeo"
)

func isolateData(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, dir)
	}
	if rel, err := filepath.Rel(dir, appdata.Dir()); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("expected a temporary data directory")
	}
}

func testGame(t *testing.T, cfg appdata.Config) *Game {
	t.Helper()
	g, problems := NewGame(neogeo.New(), Options{Game: "testcart", Config: cfg})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	return g
}

func TestSlotUndoAndResume(t *testing.T) {
	isolateData(t)
	cfg := appdata.Default()
	g := testGame(t, cfg)
	g.paused = true
	g.sys.RAM[9], g.sys.Frame()[0] = 42, 77
	if !g.saveState() {
		t.Fatal(g.osd)
	}
	g.sys.RAM[9], g.sys.Frame()[0] = 99, 11
	if !g.loadState() || !g.paused || g.sys.RAM[9] != 42 || g.sys.Frame()[0] != 77 {
		t.Fatal("paused load did not restore frame and memory", g.osd)
	}
	g.undoLoad()
	if g.sys.RAM[9] != 99 || g.sys.Frame()[0] != 11 || g.undo != nil {
		t.Fatal("failed to undo load")
	}

	g.sys.RAM[9] = 124
	g.saves.Changed()
	g.Shutdown()
	cfg.Resume = false
	clean := testGame(t, cfg)
	if clean.sys.RAM[9] != 0 {
		t.Fatal("unexpected automatic restore")
	}
	clean.saves.Changed()
	clean.setVolume(30)
	clean.Shutdown()
	saved, err := appdata.Load()
	if err != nil || !saved.Resume || saved.Volume != 30 {
		t.Fatal("one-off override leaked into settings", saved, err)
	}
	fresh := testGame(t, saved)
	if fresh.sys.RAM[9] != 124 || fresh.sys.Frame()[0] != 11 {
		t.Fatal("latest frame was lost on exit")
	}
	if !fresh.loadState() || fresh.sys.RAM[9] != 42 {
		t.Fatal("automatic save overwrote manual slot")
	}
}

func TestDamagedResumeIsPreserved(t *testing.T) {
	isolateData(t)
	cfg := appdata.Default()
	path, err := appdata.ResumePath("testcart", [32]byte{})
	if err != nil {
		t.Fatal(err)
	}
	broken := []byte("broken")
	if err := os.WriteFile(path, broken, 0600); err != nil {
		t.Fatal(err)
	}
	g := testGame(t, cfg)
	if g.osd != "resume failed - checkpoint preserved" {
		t.Fatal("expected write protection")
	}
	g.saves.Changed()
	g.Shutdown()
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(broken, data) {
		t.Fatal("bad checkpoint was overwritten", err)
	}
}

func TestWrongGameDoesNotChangeSession(t *testing.T) {
	isolateData(t)
	g := testGame(t, appdata.Default())
	path, err := appdata.StatePath(g.opt.Game, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := appdata.AtomicWrite(path, func(w io.Writer) error { return neogeo.WriteState(w, g.sys.Snapshot("other")) }); err != nil {
		t.Fatal(err)
	}
	g.sys.RAM[0] = 12
	if g.loadState() || g.undo != nil || g.sys.RAM[0] != 12 {
		t.Fatal("wrong cartridge loaded")
	}
}

func TestNVRAMCanBeCleared(t *testing.T) {
	isolateData(t)
	g := testGame(t, appdata.Default())
	g.sys.SRAM[0] = 1
	if err := g.saves.SyncNVRAM(); err != nil {
		t.Fatal(err)
	}
	if fresh := testGame(t, g.cfg); fresh.sys.SRAM[0] != 1 {
		t.Fatal("missing backup RAM")
	}
	g.sys.SRAM[0] = 0
	if err := g.saves.SyncNVRAM(); err != nil {
		t.Fatal(err)
	}
	if fresh := testGame(t, g.cfg); fresh.sys.SRAM[0] != 0 {
		t.Fatal("cleared data came back")
	}
}
