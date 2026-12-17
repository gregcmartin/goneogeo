package frontend

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/gregcmartin/goneogeo/internal/appdata"
	"github.com/gregcmartin/goneogeo/internal/neogeo"
)

func writeState(path string, st *neogeo.State) error {
	return appdata.AtomicWrite(path, func(w io.Writer) error {
		return neogeo.WriteState(w, st)
	})
}

func (g *Game) readState(path string) (*neogeo.State, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := neogeo.ReadState(f)
	if err != nil {
		return nil, err
	}
	if st.Game != g.opt.Game {
		return nil, fmt.Errorf("different game")
	}
	if err := g.sys.CheckState(st); err != nil {
		return nil, err
	}
	return st, nil
}

func (g *Game) saveState() bool {
	path, err := appdata.StatePath(g.opt.Game, g.slot)
	if err == nil {
		err = writeState(path, g.sys.Snapshot(g.opt.Game))
	}
	if err != nil {
		g.note("save failed: %v", err)
		return false
	}
	g.note("saved to slot %d", g.slot)
	return true
}

func (g *Game) loadState() bool {
	path, err := appdata.StatePath(g.opt.Game, g.slot)
	var st *neogeo.State
	if err == nil {
		st, err = g.readState(path)
	}
	if errors.Is(err, os.ErrNotExist) {
		g.note("slot %d is empty", g.slot)
		return false
	}
	if err == nil {
		undo := g.sys.Snapshot(g.opt.Game)
		err = g.restore(st)
		if err == nil {
			g.undo = undo
		}
	}
	if err != nil {
		g.note("load failed: %v", err)
		return false
	}
	g.note("loaded slot %d   F9 undo", g.slot)
	return true
}

func (g *Game) restore(st *neogeo.State) error {
	if err := g.sys.Restore(st); err != nil {
		return err
	}
	g.flushAudio()
	g.display.cached = nil
	g.changed = true
	return nil
}

func (g *Game) undoLoad() {
	if g.undo == nil {
		g.note("nothing to undo")
		return
	}
	if err := g.restore(g.undo); err != nil {
		g.note("undo failed: %v", err)
		return
	}
	g.undo = nil
	g.note("load undone")
}

// A missing checkpoint is a normal first run. If reading an existing one
// fails, keep it untouched for recovery instead of replacing it on exit.
func (g *Game) startResume() {
	if !g.cfg.Resume {
		return
	}
	path, err := appdata.ResumePath(g.opt.Game, g.sys.ROMID)
	if err == nil {
		var st *neogeo.State
		st, err = g.readState(path)
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		} else if err == nil {
			err = g.restore(st)
			if err == nil {
				g.note("resumed   F3 reset   F10 saves")
			}
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "goneo: automatic resume disabled:", err)
		g.note("resume failed - checkpoint preserved")
		return
	}
	g.resumePath = path
	g.resumeCheck = time.Now()
	g.changed = false
}

// The game thread owns all emulated state. Copy it at a frame boundary,
// then let one background writer compress and commit the detached copy.
func (g *Game) checkpoint(now time.Time) {
	if g.resumePath == "" {
		return
	}
	if g.writing != nil {
		select {
		case err := <-g.writing:
			g.writing = nil
			if err != nil {
				g.changed = true
				g.note("autosave failed")
				fmt.Fprintln(os.Stderr, "goneo: autosave:", err)
			}
		default:
			return
		}
	}
	if !g.changed || now.Sub(g.resumeCheck) < 30*time.Second {
		return
	}
	g.resumeCheck = now
	g.changed = false
	st := g.sys.Snapshot(g.opt.Game)
	done := make(chan error, 1)
	g.writing = done
	go func(path string) { done <- writeState(path, st) }(g.resumePath)
}

func (g *Game) finishResume() error {
	if g.resumePath == "" {
		return nil
	}
	if g.writing != nil {
		if err := <-g.writing; err != nil {
			g.changed = true
		}
		g.writing = nil
	}
	if !g.changed {
		return nil
	}
	return writeState(g.resumePath, g.sys.Snapshot(g.opt.Game))
}
