package neogeo

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/gregcmartin/goneogeo/internal/romset"
)

func stateMachine(t *testing.T, code byte) *System {
	t.Helper()
	// A tiny 68000 spin loop is sufficient to exercise board timing.
	set := &romset.Set{Game: &romset.Game{Cart: "rom"}, P: make([]byte, 512), C: []byte{code}}
	set.P[128], set.P[129] = 0x60, 0xfe
	bios := &romset.BIOS{Main: []byte{0, 16, 1, 0, 0, 0, 0, 128}, Zoom: GenerateZoomTable()}
	s, err := Build(set, bios, Config{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSnapshotRoundTrip(t *testing.T) {
	s := stateMachine(t, 1)
	s.P1, s.P2, s.StartSel, s.Status, s.DIP = 12, 34, 56, 78, 90
	s.Video.PaletteWrite(0xfff, 0x44ff, 0xffff)
	s.RunFrame()
	data, err := s.SaveStateBytes("test")
	if err != nil {
		t.Fatal(err)
	}
	restored := stateMachine(t, 1)
	if err := restored.LoadStateBytes(data); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Snapshot("test"), restored.Snapshot("test")) {
		t.Fatal("state mismatch before resuming")
	}
	for i := 0; i < 4; i++ {
		s.RunFrame()
		if i < 3 {
			restored.SkipFrame()
		} else {
			restored.RunFrame()
		}
	}
	if !reflect.DeepEqual(s.Snapshot("test"), restored.Snapshot("test")) {
		t.Fatal("fast forward changed board state")
	}
	if err := stateMachine(t, 2).LoadStateBytes(data); err == nil {
		t.Fatal("accepted different ROM contents")
	}
}

func TestRejectInvalidSnapshotBeforeMutating(t *testing.T) {
	s := stateMachine(t, 1)
	s.RunFrame()
	original := s.Snapshot("test")
	for name, change := range map[string]func(*State){
		"version":  func(st *State) { st.Version = 44 },
		"bank":     func(st *State) { st.Video.PaletteBank = 2 },
		"offset":   func(st *State) { st.Video.VRAMOffset = 0x8800 },
		"frame":    func(st *State) { st.Frame = nil },
		"memory":   func(st *State) { st.Z80RAM = nil },
		"operator": func(st *State) { st.YM.Channels[1].Ops[0].EnvState = -1 },
		"samples":  func(st *State) { st.YM.Pending = []int16{1} },
		"clock":    func(st *State) { st.RTC.TPHalf = 0 },
	} {
		st := s.Snapshot("test")
		st.CPU.PC++
		change(st)
		if s.Restore(st) == nil || !reflect.DeepEqual(original, s.Snapshot("test")) {
			t.Errorf("invalid %s accepted or machine changed", name)
		}
	}
	valid, err := s.SaveStateBytes("test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadState(bytes.NewReader(valid[:len(valid)-1])); err == nil {
		t.Error("accepted missing gzip trailer")
	}
	valid[len(valid)-8] ^= 1
	if _, err := ReadState(bytes.NewReader(valid)); err == nil {
		t.Error("accepted bad checksum")
	}
}

func TestRasterSlicesPreserveAudioClock(t *testing.T) {
	normal, split := stateMachine(t, 1), stateMachine(t, 1)
	split.irq2Ctrl = irq2AutoloadRepeat
	split.displayTimer = 1
	normal.RunFrame()
	split.RunFrame()
	if normal.CPU.Cycles != split.CPU.Cycles || normal.Z80.Cycles != split.Z80.Cycles {
		t.Fatal("raster slices changed CPU budgets", normal.CPU.Cycles, split.CPU.Cycles, normal.Z80.Cycles, split.Z80.Cycles)
	}
	if normal.YM.Available() == 0 || normal.YM.Available() != split.YM.Available() {
		t.Fatalf("YM frames: %d uninterrupted, %d with raster slices", normal.YM.Available(), split.YM.Available())
	}
}
