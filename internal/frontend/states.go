package frontend

import (
	"errors"
	"os"

	"github.com/gregcmartin/goneogeo/internal/neogeo"
)

func (g *Game) saveState() bool {
	if err := g.saves.Save(g.slot); err != nil {
		g.note("save failed: %v", err)
		return false
	}
	g.note("saved to slot %d", g.slot)
	return true
}

func (g *Game) loadState() bool {
	st, err := g.saves.Slot(g.slot)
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
	g.saves.Changed()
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
