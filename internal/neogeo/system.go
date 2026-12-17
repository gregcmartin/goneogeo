package neogeo

import (
	"github.com/gregcmartin/goneogeo/internal/crypt"
	"github.com/gregcmartin/goneogeo/internal/m68k"
	"github.com/gregcmartin/goneogeo/internal/ym2610"
	"github.com/gregcmartin/goneogeo/internal/z80"
)

// SoundChip is the YM2610 interface the Z80 talks to.
type SoundChip interface {
	Read(reg uint8) uint8
	Write(reg uint8, v uint8)
	Run(cycles int64)
	IRQ() bool
}

// Input bits, all active low on the hardware. Player controls live in one
// byte per player.
const (
	InUp = 1 << iota
	InDown
	InLeft
	InRight
	InA
	InB
	InC
	InD
)

// System status bits.
const (
	CoinP1 = 1 << iota
	CoinP2
	Service
)

// Start/select bits as seen in REG_STATUS_B.
const (
	StartP1 = 1 << iota
	SelectP1
	StartP2
	SelectP2
)

// IRQ2 control bits.
const (
	irq2Enable         = 0x10
	irq2LoadRelative   = 0x20
	irq2AutoloadVBlank = 0x40
	irq2AutoloadRepeat = 0x80
)

// System is a complete MVS board.
type System struct {
	CPU   *m68k.CPU
	Z80   *z80.CPU
	Video *Video
	Sound SoundChip
	YM    *ym2610.Chip

	ROMID [32]byte // fingerprint for compatible states
	ROM   []byte   // cartridge program, big-endian
	BIOS  []byte   // system BIOS, big-endian
	RAM   [0x10000]byte
	SRAM  [0x10000]byte

	bankBase        uint32
	useCartVectors  bool
	saveRAMUnlocked bool

	// Cartridge protection hook: some carts decode the $200000 bank register
	// themselves. When set it replaces the standard bank calculation.
	BankHandler func(offset uint32, data uint16) uint32
	// ProtRead handles cartridge-specific reads. It is consulted for the
	// program ROM and the $200000 bank window.
	ProtRead func(addr uint32) (uint16, bool)
	// ProtWrite handles cartridge-specific writes anywhere in ROM space.
	ProtWrite func(addr uint32, data uint16) bool
	kof98     *crypt.KOF98Prot

	// --- audio subsystem ---
	M            []byte // cartridge Z80 program
	SM1          []byte // Z80 boot ROM
	useCartAudio bool
	audioBank    [4]uint32
	audioMask    uint32
	z80RAM       [0x800]byte
	soundLatch   uint8
	soundReply   uint8
	soundPending bool
	nmiEnabled   bool
	nmiLine      bool

	// --- inputs ---
	RTC      *RTC
	P1, P2   uint8 // active low control bits
	Status   uint8 // coin and service, active low in bits 0-2
	StartSel uint8 // start and select, active low
	DIP      uint8 // MVS dip switches, active low

	// --- interrupts and timing ---
	irq1Pending bool // vblank
	irq2Pending bool // display position
	irq3Pending bool // cold reset

	irq2Ctrl       uint16
	displayCounter uint32
	displayTimer   int64 // pixel clocks until IRQ2, negative when idle

	vpos     int
	watchdog int

	// FrameDone is set once per completed frame.
	FrameDone bool

	// VideoTrace, when set, observes every video register write.
	VideoTrace func(reg uint32, v uint16)

	// IOTrace, when set, observes every write in the $380000 I/O range.
	IOTrace func(addr uint32, v uint16, mask uint16)
}

// New builds a system around already-loaded ROM images.
func New() *System {
	s := &System{Video: NewVideo(), RTC: NewRTC()}
	s.CPU = &m68k.CPU{Bus: s}
	s.Z80 = &z80.CPU{Bus: (*audioBus)(nil)}
	s.Z80.Bus = &audioBus{s}
	s.displayTimer = -1
	s.P1, s.P2 = 0xff, 0xff
	s.Status = 0xff
	s.StartSel = 0xff
	s.DIP = 0xff
	return s
}

// Reset brings the board up from cold.
func (s *System) Reset() {
	s.useCartVectors = false
	s.useCartAudio = true
	s.bankBase = 0x100000
	s.irq1Pending, s.irq2Pending = false, false
	s.irq3Pending = true // asserted out of reset until the BIOS acknowledges it
	s.irq2Ctrl = 0
	s.displayTimer = -1
	s.vpos = 0
	s.watchdog = 0

	// Non-banked carts expect these initial Z80 bank settings.
	s.setAudioBank(0, 0x1e)
	s.setAudioBank(1, 0x0e)
	s.setAudioBank(2, 0x06)
	s.setAudioBank(3, 0x02)

	s.CPU.Reset()
	s.CPU.IrqAck = nil
	s.Z80.Reset()
	s.updateInterrupts()
}

// --- interrupts -----------------------------------------------------------

func (s *System) updateInterrupts() {
	level := 0
	if s.irq1Pending {
		level = 1
	}
	if s.irq2Pending {
		level = 2
	}
	if s.irq3Pending {
		level = 3
	}
	s.CPU.SetIRQ(level)
}

func (s *System) acknowledgeInterrupt(data uint16) {
	if data&0x01 != 0 {
		s.irq3Pending = false
	}
	if data&0x02 != 0 {
		s.irq2Pending = false
	}
	if data&0x04 != 0 {
		s.irq1Pending = false
	}
	s.updateInterrupts()
}

func (s *System) reloadDisplayTimer() {
	s.displayTimer = int64(s.displayCounter) + 1
}

// --- 68000 bus ------------------------------------------------------------

func (s *System) romWord(off uint32) uint16 {
	if int(off)+1 >= len(s.ROM) {
		return 0xffff
	}
	return uint16(s.ROM[off])<<8 | uint16(s.ROM[off+1])
}

func (s *System) biosWord(off uint32) uint16 {
	if int(off)+1 >= len(s.BIOS) {
		return 0xffff
	}
	return uint16(s.BIOS[off])<<8 | uint16(s.BIOS[off+1])
}

// unmapped mimics the data bus floating with the next opcode on it, which a
// few carts sample as a weak form of protection.
func (s *System) unmapped() uint16 {
	pc := s.CPU.PC & 0xffffff
	if pc < uint32(len(s.ROM))-1 {
		return s.romWord(pc)
	}
	return 0xffff
}

// Read16 implements the 68000 bus.
func (s *System) Read16(addr uint32) uint16 {
	addr &= 0xffffff
	switch {
	case addr < 0x100000:
		if addr < 0x80 {
			if s.useCartVectors {
				return s.romWord(addr)
			}
			return s.biosWord(addr)
		}
		if s.ProtRead != nil {
			if v, ok := s.ProtRead(addr); ok {
				return v
			}
		}
		return s.romWord(addr)

	case addr < 0x200000:
		a := addr & 0xffff
		return uint16(s.RAM[a])<<8 | uint16(s.RAM[a+1])

	case addr < 0x300000:
		if s.ProtRead != nil {
			if v, ok := s.ProtRead(addr); ok {
				return v
			}
		}
		return s.romWord(s.bankBase + (addr & 0xfffff))

	case addr < 0x320000:
		if addr&0x01ff80 == 0x000080 { // $300080 test port
			return 0xffff
		}
		return uint16(s.P1)<<8 | uint16(s.DIP)

	case addr < 0x340000:
		// REG_SOUND in the high byte, REG_STATUS_A in the low byte: coin and
		// service in bits 0-2, slot sense in bit 5, and the calendar's time
		// pulse and serial output in bits 6 and 7.
		st := s.Status&0x07 | 0x18
		if s.RTC.TP() {
			st |= 0x40
		}
		if s.RTC.DataOut() {
			st |= 0x80
		}
		return uint16(s.soundReply)<<8 | uint16(st)

	case addr < 0x360000:
		return uint16(s.P2)<<8 | 0x00ff

	case addr < 0x380000:
		return s.unmapped()

	case addr < 0x3a0000:
		// REG_STATUS_B: start/select in bits 8-11, memory card status in
		// 12-14 (7 = no card), and the MVS/AES flag in bit 15.
		hi := s.StartSel&0x0f | 0x70 | 0x80
		return uint16(hi)<<8 | 0x00ff

	case addr < 0x3c0000:
		return s.unmapped()

	case addr < 0x3e0000:
		return s.Video.ReadRegister((addr>>1)&3, s.vpos)

	case addr < 0x400000:
		return s.unmapped()

	case addr < 0x800000:
		return s.Video.PaletteRead((addr & 0x1fff) >> 1)

	case addr < 0x801000:
		return 0xffff // no memory card fitted

	case addr >= 0xc00000 && addr < 0xd00000:
		return s.biosWord(addr & 0x1ffff)

	case addr >= 0xd00000 && addr < 0xe00000:
		a := addr & 0xffff
		return uint16(s.SRAM[a])<<8 | uint16(s.SRAM[a+1])
	}
	return s.unmapped()
}

// Read8 selects a byte out of the 16-bit bus.
func (s *System) Read8(addr uint32) uint8 {
	addr &= 0xffffff
	if addr >= 0x100000 && addr < 0x200000 {
		return s.RAM[addr&0xffff]
	}
	w := s.Read16(addr &^ 1)
	if addr&1 == 0 {
		return uint8(w >> 8)
	}
	return uint8(w)
}

// Write16 implements the 68000 bus.
func (s *System) Write16(addr uint32, v uint16) { s.write(addr, v, 0xffff) }

// Write8 writes a byte with the appropriate half of the bus enabled.
func (s *System) Write8(addr uint32, v uint8) {
	if addr&1 == 0 {
		s.write(addr&^1, uint16(v)<<8, 0xff00)
	} else {
		s.write(addr&^1, uint16(v), 0x00ff)
	}
}

func (s *System) write(addr uint32, v uint16, mask uint16) {
	addr &= 0xffffff
	switch {
	case addr < 0x100000:
		// Program ROM: writes are ignored unless a protection chip listens.
		if s.ProtWrite != nil {
			s.ProtWrite(addr, v)
		}

	case addr < 0x200000:
		a := addr & 0xffff
		if mask&0xff00 != 0 {
			s.RAM[a] = uint8(v >> 8)
		}
		if mask&0x00ff != 0 {
			s.RAM[a+1] = uint8(v)
		}

	case addr < 0x300000:
		if s.ProtWrite != nil && s.ProtWrite(addr, v) {
			return
		}
		if addr >= 0x2ffff0 {
			s.setBank(addr, v)
		} else if s.BankHandler != nil {
			s.bankBase = s.BankHandler(addr, v)
		}

	case addr < 0x320000:
		s.watchdog = 0 // any write here kicks the watchdog

	case addr < 0x340000:
		if mask&0xff00 != 0 {
			s.soundLatch = uint8(v >> 8)
			s.soundPending = true
			s.updateSoundNMI()
		}

	case addr < 0x380000:
		// Unmapped.

	case addr < 0x3a0000:
		// I/O control: calendar serial port, coin counters and LEDs.
		if s.IOTrace != nil {
			s.IOTrace(addr, v, mask)
		}
		// The 8-bit handler sees the word index, so offset $28 is the
		// calendar port at byte address $380051.
		if mask&0x00ff != 0 {
			if off := (addr >> 1) & 0x7f; off&0x78 == 0x28 {
				s.RTC.Control(uint8(v))
			}
		}

	case addr < 0x3c0000:
		s.systemLatch(addr)

	case addr < 0x3e0000:
		s.videoWrite(addr, v, mask)

	case addr < 0x400000:
		// Unmapped.

	case addr < 0x800000:
		s.Video.PaletteWrite((addr&0x1fff)>>1, v, mask)

	case addr >= 0xd00000 && addr < 0xe00000:
		if !s.saveRAMUnlocked {
			return
		}
		a := addr & 0xffff
		if mask&0xff00 != 0 {
			s.SRAM[a] = uint8(v >> 8)
		}
		if mask&0x00ff != 0 {
			s.SRAM[a+1] = uint8(v)
		}
	}
}

// setBank handles the standard $2FFFF0 bank register.
func (s *System) setBank(addr uint32, v uint16) {
	if s.BankHandler != nil {
		s.bankBase = s.BankHandler(addr, v)
		return
	}
	bank := uint32(v & 0x07)
	if (bank+1)*0x100000 >= uint32(len(s.ROM)) {
		bank = 0
	}
	s.bankBase = (bank + 1) * 0x100000
}

// systemLatch decodes the addressable latch at $3A0000. The latch index comes
// from address bits 3-1 and the value from bit 4.
func (s *System) systemLatch(addr uint32) {
	idx := (addr >> 1) & 7
	on := addr&0x10 != 0
	switch idx {
	case 0:
		s.Video.SetScreenShadow(on)
	case 1:
		s.useCartVectors = on
	case 2, 3, 4:
		// Memory card write enable and register select.
	case 5:
		s.useCartAudio = on
		s.Video.FixedLayerSource = on
	case 6:
		s.saveRAMUnlocked = on
	case 7:
		bank := 0
		if on {
			bank = 1
		}
		s.Video.SetPaletteBank(bank)
	}
}

func (s *System) videoWrite(addr uint32, v uint16, mask uint16) {
	if mask == 0x00ff {
		return // byte writes to the low half are not decoded
	}
	if mask == 0xff00 {
		v = v&0xff00 | v>>8 // the MSB is mirrored into both halves
	}
	off := (addr >> 1) & 7
	if s.VideoTrace != nil {
		s.VideoTrace(off, v)
	}
	switch off {
	case 0, 1, 2:
		s.Video.WriteRegister(off, v)
	case 3:
		s.Video.WriteRegister(off, v)
		s.irq2Ctrl = v & 0x00f0
	case 4:
		s.displayCounter = s.displayCounter&0x0000ffff | uint32(v)<<16
	case 5:
		s.displayCounter = s.displayCounter&0xffff0000 | uint32(v)
		if s.irq2Ctrl&irq2LoadRelative != 0 {
			s.reloadDisplayTimer()
		}
	case 6:
		s.acknowledgeInterrupt(v)
	case 7:
		// PAL timer pause, LSPC2 only.
	}
}

// --- Z80 bus --------------------------------------------------------------

type audioBus struct{ s *System }

func (a *audioBus) Read(addr uint16) uint8 {
	s := a.s
	switch {
	case addr < 0x8000:
		if !s.useCartAudio && len(s.SM1) > 0 {
			return s.SM1[uint32(addr)&uint32(len(s.SM1)-1)]
		}
		if int(addr) < len(s.M) {
			return s.M[addr]
		}
	case addr < 0xc000:
		return s.audioByte(s.audioBank[3] + uint32(addr-0x8000))
	case addr < 0xe000:
		return s.audioByte(s.audioBank[2] + uint32(addr-0xc000))
	case addr < 0xf000:
		return s.audioByte(s.audioBank[1] + uint32(addr-0xe000))
	case addr < 0xf800:
		return s.audioByte(s.audioBank[0] + uint32(addr-0xf000))
	default:
		return s.z80RAM[addr&0x7ff]
	}
	return 0
}

func (s *System) audioByte(off uint32) uint8 {
	if int(off) < len(s.M) {
		return s.M[off]
	}
	return 0
}

func (a *audioBus) Write(addr uint16, v uint8) {
	if addr >= 0xf800 {
		a.s.z80RAM[addr&0x7ff] = v
	}
}

func (a *audioBus) In(port uint16) uint8 {
	s := a.s
	switch port & 0x0f {
	case 0x00:
		s.soundPending = false
		s.updateSoundNMI()
		return s.soundLatch
	case 0x04, 0x05, 0x06, 0x07:
		if s.Sound != nil {
			return s.Sound.Read(uint8(port & 3))
		}
		return 0
	case 0x08, 0x09, 0x0a, 0x0b:
		// Reading selects a Z80 ROM bank; the bank number is the high byte.
		s.setAudioBank(int(port&3), uint32(port>>8))
		return 0
	}
	return 0
}

func (a *audioBus) Out(port uint16, v uint8) {
	s := a.s
	switch port & 0x1f {
	case 0x04, 0x05, 0x06, 0x07:
		if s.Sound != nil {
			s.Sound.Write(uint8(port&3), v)
		}
	case 0x08:
		s.nmiEnabled = true
		s.updateSoundNMI()
	case 0x18:
		s.nmiEnabled = false
		s.updateSoundNMI()
	case 0x0c:
		s.soundReply = v
	}
}

// setAudioBank maps one of the four banked Z80 windows.
func (s *System) setAudioBank(region int, bank uint32) {
	if len(s.M) <= 0x10000 {
		s.audioBank[region] = 0
		return
	}
	mask := (uint32(len(s.M)) - 0x10000 - 1) & 0x3ffff
	s.audioBank[region] = 0x10000 + ((bank << uint(11+region)) & mask)
}

func (s *System) updateSoundNMI() {
	line := s.soundPending && s.nmiEnabled
	if line && !s.nmiLine {
		s.Z80.TriggerNMI()
	}
	s.nmiLine = line
}

// --- scheduling -----------------------------------------------------------

// cyclesPerLine is one scanline of 68000 time: 384 pixels at two CPU cycles
// each.
const cyclesPerLine = HTotal * 2

// RunFrame advances the whole board by one video frame.
func (s *System) RunFrame() { s.runFrame(true) }

// SkipFrame runs the same board cycles and sprite latches without painting
// an intermediate frame that fast-forward will never display.
func (s *System) SkipFrame() { s.runFrame(false) }

func (s *System) runFrame(render bool) {
	s.FrameDone = false
	for line := 0; line < VTotal; line++ {
		s.runScanline(line, render)
	}
	s.FrameDone = true
}

func (s *System) runScanline(line int, render bool) {
	s.vpos = line

	// The line drawn is the previous one; sprites for this line are latched
	// now, matching the hardware's one-line pipeline.
	if render && line > 0 {
		s.Video.DrawLine(line - 1)
	}
	s.Video.ParseSprites(line)

	if line == VBStart {
		s.irq1Pending = true
		s.updateInterrupts()
		s.Video.TickAutoAnimation()
		if s.irq2Ctrl&irq2AutoloadVBlank != 0 {
			s.reloadDisplayTimer()
		}
		s.tickWatchdog()
	}

	// Use cumulative targets within the line. An instruction can run
	// past a slice boundary and three 68000 clocks make one Z80 clock.
	// Rounding each slice independently would lose audio ticks or execute
	// too many instructions for short repeating raster timers.
	mainStart, audioStart := s.CPU.Cycles, s.Z80.Cycles
	var elapsed int64
	remaining := int64(HTotal)
	for remaining > 0 {
		step := remaining
		if s.displayTimer >= 0 && s.displayTimer < step {
			step = s.displayTimer
			if step == 0 {
				step = 1
			}
		}
		prev := elapsed
		elapsed += step * 2
		if budget := mainStart + elapsed - s.CPU.Cycles; budget > 0 {
			s.CPU.Run(budget)
		}
		s.RTC.Run(step * 2)
		if s.Sound != nil {
			s.Sound.Run(elapsed/3 - prev/3)
			s.Z80.SetIRQ(s.Sound.IRQ())
		}
		if budget := audioStart + elapsed/3 - s.Z80.Cycles; budget > 0 {
			s.Z80.Run(budget)
		}

		if s.displayTimer >= 0 {
			s.displayTimer -= step
			if s.displayTimer <= 0 {
				s.displayTimer = -1
				if s.irq2Ctrl&irq2Enable != 0 {
					s.irq2Pending = true
					s.updateInterrupts()
				}
				if s.irq2Ctrl&irq2AutoloadRepeat != 0 {
					s.reloadDisplayTimer()
				}
			}
		}
		remaining -= step
	}
}

// tickWatchdog resets the board if the game stops kicking it.
func (s *System) tickWatchdog() {
	s.watchdog++
	if s.watchdog > 9 {
		s.watchdog = 0
		s.Reset()
	}
}

// Frame returns the current RGBA image.
func (s *System) Frame() []byte { return s.Video.Frame }
