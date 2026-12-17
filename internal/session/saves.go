package session

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/gregcmartin/goneogeo/internal/appdata"
	"github.com/gregcmartin/goneogeo/internal/neogeo"
)

// Saves is owned by the emulation thread. Only detached snapshots are sent to disk
// in the background. Manual slots and automatic resume never share a file.
type Saves struct {
	sys         *neogeo.System
	game        string
	nvramHash   uint64
	nvramCheck  time.Time
	resumePath  string
	resumeCheck time.Time
	writing     chan error
	changed     bool
}

func NewSaves(sys *neogeo.System, game string) (*Saves, error) {
	err := LoadNVRAM(sys, game)
	return &Saves{sys: sys, game: game, nvramHash: fnv1a(sys.SRAM[:]), nvramCheck: time.Now()}, err
}

func (g *Saves) Changed() { g.changed = true }

func (g *Saves) Save(slot int) error {
	path, err := appdata.StatePath(g.game, slot)
	if err != nil {
		return err
	}
	return writeState(path, g.sys.Snapshot(g.game))
}

func (g *Saves) Slot(slot int) (*neogeo.State, error) {
	path, err := appdata.StatePath(g.game, slot)
	if err != nil {
		return nil, err
	}
	return g.Read(path)
}

func writeState(path string, st *neogeo.State) error {
	return appdata.AtomicWrite(path, func(w io.Writer) error {
		return neogeo.WriteState(w, st)
	})
}

func (g *Saves) Read(path string) (*neogeo.State, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := neogeo.ReadState(f)
	if err != nil {
		return nil, err
	}
	if st.Game != g.game {
		return nil, fmt.Errorf("different game")
	}
	if err := g.sys.CheckState(st); err != nil {
		return nil, err
	}
	return st, nil
}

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

func (g *Saves) SyncNVRAM() error {
	h := fnv1a(g.sys.SRAM[:])
	if h == g.nvramHash {
		return nil
	}
	if err := SaveNVRAM(g.sys, g.game); err != nil {
		return err
	}
	g.nvramHash = h
	return nil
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

// Resume enables checkpoints only after a successful read or on a first run.
// Preserve a damaged checkpoint for recovery.
func (g *Saves) Resume() (bool, error) {
	path, err := appdata.ResumePath(g.game, g.sys.ROMID)
	if err != nil {
		return false, err
	}
	st, err := g.Read(path)
	if err == nil {
		if err = g.sys.Restore(st); err != nil {
			return false, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	g.resumePath = path
	g.resumeCheck = time.Now()
	g.changed = false
	return st != nil, nil
}

// Tick is called at a frame boundary, even on the desktop pause screen.
func (g *Saves) Tick(now time.Time) error {
	if now.Sub(g.nvramCheck) > 10*time.Second {
		g.nvramCheck = now
		if err := g.SyncNVRAM(); err != nil {
			return fmt.Errorf("cartridge memory: %w", err)
		}
	}
	if g.resumePath == "" {
		return nil
	}
	if g.writing != nil {
		select {
		case err := <-g.writing:
			g.writing = nil
			if err != nil {
				g.changed = true
				return err
			}
		default:
			return nil
		}
	}
	if !g.changed || now.Sub(g.resumeCheck) < 30*time.Second {
		return nil
	}
	g.resumeCheck = now
	g.changed = false
	st := g.sys.Snapshot(g.game)
	done := make(chan error, 1)
	g.writing = done
	go func(path string) { done <- writeState(path, st) }(g.resumePath)
	return nil
}

// Flush waits for any older checkpoint before saving the newest frame.
func (g *Saves) Flush() error {
	err := g.SyncNVRAM()
	if g.writing != nil {
		if e := <-g.writing; e != nil {
			g.changed = true
		}
		g.writing = nil
	}
	if g.resumePath != "" && g.changed {
		if e := writeState(g.resumePath, g.sys.Snapshot(g.game)); e != nil {
			return errors.Join(err, e)
		}
		g.changed = false
		g.resumeCheck = time.Now()
	}
	return err
}
