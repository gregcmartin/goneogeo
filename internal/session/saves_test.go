package session

import (
	"path/filepath"
	"testing"
	"time"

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

func TestCheckpoints(t *testing.T) {
	isolateData(t)
	start := func() *Saves {
		saves, err := NewSaves(neogeo.New(), "testcart")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := saves.Resume(); err != nil {
			t.Fatal(err)
		}
		return saves
	}
	g := start()
	g.sys.RAM[9] = 99
	g.Changed()
	g.Tick(g.resumeCheck.Add(29 * time.Second))
	if g.writing != nil {
		t.Fatal("early autosave")
	}
	g.Tick(g.resumeCheck.Add(30 * time.Second))
	if g.writing == nil {
		t.Fatal("missing autosave")
	}
	// Simulate another frame while compression is running.
	g.sys.RAM[9] = 123
	g.Changed()
	if err := <-g.writing; err != nil {
		t.Fatal(err)
	}
	g.writing = nil
	if fresh := start(); fresh.sys.RAM[9] != 99 {
		t.Fatal("checkpoint was not a detached snapshot")
	}
	g.Tick(g.resumeCheck.Add(time.Minute))
	g.sys.RAM[9] = 124
	g.Changed()
	if err := g.Flush(); err != nil {
		t.Fatal(err)
	}

	if fresh := start(); fresh.sys.RAM[9] != 124 {
		t.Fatal("latest frame was lost")
	}
	if g.changed {
		t.Fatal("flushed checkpoint still marked dirty")
	}
}
