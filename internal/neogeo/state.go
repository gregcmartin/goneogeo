package neogeo

import (
	"bytes"
	"compress/gzip"
	"encoding/gob"
	"fmt"
	"io"

	"github.com/gregcmartin/goneogeo/internal/m68k"
	"github.com/gregcmartin/goneogeo/internal/ym2610"
	"github.com/gregcmartin/goneogeo/internal/z80"
)

// stateMagic and stateVersion guard against loading a file written by a
// different build. Bump the version whenever a snapshot field changes
// meaning, so old states are refused rather than silently misread.
const (
	stateMagic   = "goneoST1"
	stateVersion = 2
)

// VideoState is the LSPC's live state.
type VideoState struct {
	VRAM    [0x8800]uint16
	Palette [2][0x1000]uint16

	PaletteBank  int
	ScreenShadow bool

	VRAMOffset  uint16
	VRAMReadBuf uint16
	VRAMModulo  uint16

	AutoAnimSpeed        uint8
	AutoAnimDisabled     bool
	AutoAnimCounter      uint8
	AutoAnimFrameCounter uint8

	FixedLayerSource bool
}

// RTCState is the calendar chip.
type RTCState struct {
	Shift    [6]uint8
	CmdReg   uint8
	Counter  [6]uint8
	Cmd      uint8
	DataIn   bool
	Clk      bool
	Stb      bool
	TP       bool
	DataOut  bool
	TPAccum  int64
	TPHalf   int64
	OutAccum int64
	OutHalf  int64
	SecAccum int64
	Hold     bool
}

// State is a complete machine snapshot.
type State struct {
	Magic   string
	Version int
	Game    string

	// Added in version 2. Older manual slots have no framebuffer or ROM ID.
	ROMID                         [32]byte
	Frame                         []byte
	P1, P2, StartSel, Status, DIP uint8
	KOF98Mode                     int

	CPU   m68k.State
	Z80   z80.State
	YM    ym2610.State
	Video VideoState
	RTC   RTCState

	RAM    []byte
	SRAM   []byte
	Z80RAM []byte

	BankBase        uint32
	UseCartVectors  bool
	SaveRAMUnlocked bool
	UseCartAudio    bool
	AudioBank       [4]uint32

	SoundLatch   uint8
	SoundReply   uint8
	SoundPending bool
	NMIEnabled   bool
	NMILine      bool

	IRQ1Pending    bool
	IRQ2Pending    bool
	IRQ3Pending    bool
	IRQ2Ctrl       uint16
	DisplayCounter uint32
	DisplayTimer   int64
	VPos           int
	Watchdog       int
}

// Snapshot captures the whole machine.
func (s *System) Snapshot(game string) *State {
	st := &State{
		Magic: stateMagic, Version: stateVersion, Game: game,
		ROMID: s.ROMID, Frame: append([]byte(nil), s.Frame()...),
		P1: s.P1, P2: s.P2, StartSel: s.StartSel, Status: s.Status, DIP: s.DIP,
		CPU: s.CPU.Snapshot(), Z80: s.Z80.Snapshot(),
		RAM:    append([]byte(nil), s.RAM[:]...),
		SRAM:   append([]byte(nil), s.SRAM[:]...),
		Z80RAM: append([]byte(nil), s.z80RAM[:]...),

		BankBase: s.bankBase, UseCartVectors: s.useCartVectors,
		SaveRAMUnlocked: s.saveRAMUnlocked, UseCartAudio: s.useCartAudio,
		AudioBank: s.audioBank,

		SoundLatch: s.soundLatch, SoundReply: s.soundReply,
		SoundPending: s.soundPending, NMIEnabled: s.nmiEnabled, NMILine: s.nmiLine,

		IRQ1Pending: s.irq1Pending, IRQ2Pending: s.irq2Pending, IRQ3Pending: s.irq3Pending,
		IRQ2Ctrl: s.irq2Ctrl, DisplayCounter: s.displayCounter,
		DisplayTimer: s.displayTimer, VPos: s.vpos, Watchdog: s.watchdog,
	}
	if s.kof98 != nil {
		st.KOF98Mode = s.kof98.Mode
	}
	if s.YM != nil {
		st.YM = s.YM.Snapshot()
	}

	v := s.Video
	st.Video = VideoState{
		VRAM: v.VRAM, Palette: v.Palette,
		PaletteBank: v.paletteBank, ScreenShadow: v.screenShadow,
		VRAMOffset: v.vramOffset, VRAMReadBuf: v.vramReadBuf, VRAMModulo: v.vramModulo,
		AutoAnimSpeed: v.autoAnimSpeed, AutoAnimDisabled: v.autoAnimDisabled,
		AutoAnimCounter: v.autoAnimCounter, AutoAnimFrameCounter: v.autoAnimFrameCounter,
		FixedLayerSource: v.FixedLayerSource,
	}

	r := s.RTC
	st.RTC = RTCState{
		Shift: r.shift, CmdReg: r.cmdReg, Counter: r.counter, Cmd: r.cmd,
		DataIn: r.dataIn, Clk: r.clk, Stb: r.stb, TP: r.tp, DataOut: r.dataOut,
		TPAccum: r.tpAccum, TPHalf: r.tpHalf, OutAccum: r.outAccum,
		OutHalf: r.outHalf, SecAccum: r.secAccum, Hold: r.holdOutput,
	}
	return st
}

// CheckState validates before touching the board. This is also used by
// the slot browser to distinguish old or incompatible saves.
func (s *System) CheckState(st *State) error {
	if st == nil || st.Magic != stateMagic {
		return fmt.Errorf("not a goneo save state")
	}
	switch st.Version {
	case 1:
		// Original manual states can still be loaded by set name.
		if len(st.Frame) != 0 {
			return fmt.Errorf("invalid legacy frame")
		}
	case stateVersion:
		if st.ROMID != s.ROMID {
			return fmt.Errorf("different cartridge or BIOS")
		}
		if len(st.Frame) != len(s.Frame()) {
			return fmt.Errorf("invalid frame size")
		}
	default:
		return fmt.Errorf("unsupported state version %d", st.Version)
	}
	if len(st.RAM) != len(s.RAM) || len(st.SRAM) != len(s.SRAM) || len(st.Z80RAM) != len(s.z80RAM) {
		return fmt.Errorf("invalid memory sizes")
	}
	if uint(st.Video.PaletteBank) >= 2 || int(st.Video.VRAMOffset) >= len(s.Video.VRAM) ||
		uint(st.VPos) >= VTotal || uint(st.KOF98Mode) > 2 {
		return fmt.Errorf("invalid board registers")
	}
	r := &st.RTC
	if r.TPHalf < 1 || r.TPAccum < 0 || r.TPAccum >= r.TPHalf || r.OutHalf < 1 || r.OutAccum < 0 || r.OutAccum >= r.OutHalf ||
		r.SecAccum < 0 || r.SecAccum >= CPUClock {
		return fmt.Errorf("invalid calendar timing")
	}
	if s.YM != nil && !s.YM.ValidState(&st.YM) {
		return fmt.Errorf("invalid audio state")
	}
	return nil
}

// Restore puts the machine back into a snapshotted state.
func (s *System) Restore(st *State) error {
	if err := s.CheckState(st); err != nil {
		return err
	}

	if st.Version >= 2 {
		copy(s.Frame(), st.Frame)
		s.P1, s.P2, s.StartSel, s.Status, s.DIP = st.P1, st.P2, st.StartSel, st.Status, st.DIP
		if s.kof98 != nil {
			s.kof98.Mode = st.KOF98Mode
		}
	}
	s.CPU.Restore(st.CPU)
	s.Z80.Restore(st.Z80)
	if s.YM != nil {
		s.YM.Restore(st.YM)
	}
	copy(s.RAM[:], st.RAM)
	copy(s.SRAM[:], st.SRAM)
	copy(s.z80RAM[:], st.Z80RAM)

	s.bankBase, s.useCartVectors = st.BankBase, st.UseCartVectors
	s.saveRAMUnlocked, s.useCartAudio = st.SaveRAMUnlocked, st.UseCartAudio
	s.audioBank = st.AudioBank

	s.soundLatch, s.soundReply = st.SoundLatch, st.SoundReply
	s.soundPending, s.nmiEnabled, s.nmiLine = st.SoundPending, st.NMIEnabled, st.NMILine

	s.irq1Pending, s.irq2Pending, s.irq3Pending = st.IRQ1Pending, st.IRQ2Pending, st.IRQ3Pending
	s.irq2Ctrl, s.displayCounter = st.IRQ2Ctrl, st.DisplayCounter
	s.displayTimer, s.vpos, s.watchdog = st.DisplayTimer, st.VPos, st.Watchdog

	v := s.Video
	v.VRAM, v.Palette = st.Video.VRAM, st.Video.Palette
	v.paletteBank, v.screenShadow = st.Video.PaletteBank, st.Video.ScreenShadow
	v.vramOffset, v.vramReadBuf, v.vramModulo = st.Video.VRAMOffset, st.Video.VRAMReadBuf, st.Video.VRAMModulo
	v.autoAnimSpeed, v.autoAnimDisabled = st.Video.AutoAnimSpeed, st.Video.AutoAnimDisabled
	v.autoAnimCounter, v.autoAnimFrameCounter = st.Video.AutoAnimCounter, st.Video.AutoAnimFrameCounter
	v.FixedLayerSource = st.Video.FixedLayerSource
	v.rebuildPens()
	if st.Version == 1 {
		// Legacy saves omitted the image. Reconstruct a preview for paused
		// loads without changing latched VRAM or advancing any clocks.
		for line := VBEnd; line < VBStart; line++ {
			v.ParseSprites(line)
			v.DrawLine(line)
		}
		v.VRAM = st.Video.VRAM
	}

	r := s.RTC
	r.shift, r.cmdReg, r.counter, r.cmd = st.RTC.Shift, st.RTC.CmdReg, st.RTC.Counter, st.RTC.Cmd
	r.dataIn, r.clk, r.stb = st.RTC.DataIn, st.RTC.Clk, st.RTC.Stb
	r.tp, r.dataOut = st.RTC.TP, st.RTC.DataOut
	r.tpAccum, r.tpHalf = st.RTC.TPAccum, st.RTC.TPHalf
	r.outAccum, r.outHalf = st.RTC.OutAccum, st.RTC.OutHalf
	r.secAccum, r.holdOutput = st.RTC.SecAccum, st.RTC.Hold

	s.updateInterrupts()
	return nil
}

// WriteState serialises a snapshot, gzipped.
func WriteState(w io.Writer, st *State) error {
	zw, err := gzip.NewWriterLevel(w, gzip.BestSpeed)
	if err != nil {
		return err
	}
	if err := gob.NewEncoder(zw).Encode(st); err != nil {
		return err
	}
	return zw.Close()
}

// ReadState deserialises a snapshot.
func ReadState(r io.Reader) (*State, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("not a goneo save state: %w", err)
	}
	defer zr.Close()
	// Read through the trailer to verify the gzip length and checksum.
	// Decoding a single gob directly can succeed on a truncated stream.
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(zr, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("state too large")
	}
	var st State
	buf := bytes.NewReader(data)
	if err := gob.NewDecoder(buf).Decode(&st); err != nil {
		return nil, err
	}
	if buf.Len() != 0 {
		return nil, fmt.Errorf("trailing state data")
	}
	return &st, nil
}

// SaveStateBytes is a convenience wrapper used by the tests.
func (s *System) SaveStateBytes(game string) ([]byte, error) {
	var buf bytes.Buffer
	if err := WriteState(&buf, s.Snapshot(game)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// LoadStateBytes restores from a serialised snapshot.
func (s *System) LoadStateBytes(b []byte) error {
	st, err := ReadState(bytes.NewReader(b))
	if err != nil {
		return err
	}
	return s.Restore(st)
}
