package romset

import (
	"fmt"
	"path/filepath"
	"strings"
)

// BIOSOption is one selectable system BIOS image.
type BIOSOption struct {
	Tag  string
	Desc string
	File string
	Size uint32
	CRC  uint32
}

// biosOptions lists the system BIOS images MAME knows about.
var biosOptions = []BIOSOption{
	{Tag: "euro", Desc: "Europe MVS (Ver. 2)", File: "sp-s2.sp1", Size: 0x20000, CRC: 0x9036d879},
	{Tag: "euro-s1", Desc: "Europe MVS (Ver. 1)", File: "sp-s.sp1", Size: 0x20000, CRC: 0xc7f2fa45},
	{Tag: "asia-mv1c", Desc: "Asia NEO-MVH MV1C", File: "sp-45.sp1", Size: 0x80000, CRC: 0x03cc9f6a},
	{Tag: "asia-mv1b", Desc: "Asia MV1B", File: "sp-s3.sp1", Size: 0x20000, CRC: 0x91b64be3},
	{Tag: "us", Desc: "US MVS (Ver. 2?)", File: "sp-u2.sp1", Size: 0x20000, CRC: 0xe72943de},
	{Tag: "us-e", Desc: "US MVS (Ver. 1)", File: "sp-e.sp1", Size: 0x20000, CRC: 0x2723a5b5},
	{Tag: "us-v2", Desc: "US MVS (4 slot, Ver 2)", File: "sp1-u2", Size: 0x20000, CRC: 0x62f021f4},
	{Tag: "us-u4", Desc: "US MVS (U4)", File: "sp1-u4.bin", Size: 0x20000, CRC: 0x1179a30f},
	{Tag: "us-u3", Desc: "US MVS (U3)", File: "sp1-u3.bin", Size: 0x20000, CRC: 0x2025b7a2},
	{Tag: "japan", Desc: "Japan MVS (Ver. 3)", File: "vs-bios.rom", Size: 0x20000, CRC: 0xf0e8f27d},
	{Tag: "japan-s2", Desc: "Japan MVS (Ver. 2)", File: "sp-j2.sp1", Size: 0x20000, CRC: 0xacede59c},
	{Tag: "japan-s1", Desc: "Japan MVS (Ver. 1)", File: "sp1.jipan.1024", Size: 0x20000, CRC: 0x9fb0abe4},
	{Tag: "japan-mv1b", Desc: "Japan MV1B", File: "japan-j3.bin", Size: 0x20000, CRC: 0xdff6d41f},
	{Tag: "japan-j3a", Desc: "Japan MVS (J3, alt)", File: "sp1-j3.bin", Size: 0x20000, CRC: 0xfbc6d469},
	{Tag: "japan-mv1c", Desc: "Japan NEO-MVH MV1C", File: "sp-j3.sp1", Size: 0x80000, CRC: 0x486cb450},
	{Tag: "japan-hotel", Desc: "Custom Japanese Hotel", File: "sp-1v1_3db8c.bin", Size: 0x20000, CRC: 0x162f0ebe},
}

// The three fixed system ROMs every board carries.
var (
	sfixROM = BIOSOption{Tag: "sfix", Desc: "BIOS fix layer font", File: "sfix.sfix", Size: 0x20000, CRC: 0xc2ea0cfd}
	sm1ROM  = BIOSOption{Tag: "sm1", Desc: "Z80 sound BIOS", File: "sm1.sm1", Size: 0x20000, CRC: 0x94416d67}
	zoomROM = BIOSOption{Tag: "zoom", Desc: "sprite shrink table", File: "000-lo.lo", Size: 0x20000, CRC: 0x5a86cff2}
)

// BIOS holds the assembled system ROMs.
type BIOS struct {
	Main   []byte // 68000 BIOS, byte-swapped to big-endian
	SFix   []byte // fix layer font
	SM1    []byte // Z80 boot ROM
	Zoom   []byte // 000-lo.lo shrink table
	Source string // where it came from, for the status line
	Tag    string
}

// BIOSOptions lists the selectable system BIOS images.
func BIOSOptions() []BIOSOption { return biosOptions }

// MemFile is a ROM image supplied from memory, such as one compiled into the
// binary.
type MemFile struct {
	Name string
	Data []byte
	CRC  uint32
}

// memArchive adapts a set of MemFiles to the archive search interface.
type memArchive struct {
	byCRC  map[uint32][]byte
	byName map[string][]byte
}

func newMemArchive(files []MemFile) *memArchive {
	m := &memArchive{byCRC: map[uint32][]byte{}, byName: map[string][]byte{}}
	for _, f := range files {
		if f.CRC != 0 {
			if _, dup := m.byCRC[f.CRC]; !dup {
				m.byCRC[f.CRC] = f.Data
			}
		}
		m.byName[strings.ToLower(f.Name)] = f.Data
	}
	return m
}

func (m *memArchive) find(crc uint32, name string) []byte {
	if m == nil {
		return nil
	}
	if d, ok := m.byCRC[crc]; ok {
		return d
	}
	if d, ok := m.byName[strings.ToLower(name)]; ok {
		return d
	}
	return nil
}

// findBIOS locates a system ROM by CRC, falling back to its file name.
func findBIOS(archives []*archive, o BIOSOption) []byte {
	if data, err := find(archives, o.CRC, o.File); err == nil {
		return data
	}
	return nil
}

// LoadBIOS assembles the system ROMs. It searches, in order: an explicit
// biosPath, a neogeo.zip beside the cartridge, and the cartridge zip itself
// (many sets bundle the BIOS). Anything still missing is filled in by the
// caller from the embedded open-source BIOS.
//
// tag selects which regional BIOS to prefer; an empty tag takes the first
// one present.
func LoadBIOS(cartPath, biosPath, tag string, embedded []MemFile) (*BIOS, error) {
	var archives []*archive
	var names []string
	add := func(p string) {
		if p == "" || !FileExists(p) {
			return
		}
		if a, err := openArchive(p); err == nil {
			archives = append(archives, a)
			names = append(names, filepath.Base(p))
		}
	}
	add(biosPath)
	if cartPath != "" {
		add(filepath.Join(filepath.Dir(cartPath), "neogeo.zip"))
		add(cartPath)
	}
	defer func() {
		for _, a := range archives {
			a.close()
		}
	}()

	mem := newMemArchive(embedded)

	b := &BIOS{Source: strings.Join(names, ", ")}
	if len(archives) == 0 && len(embedded) == 0 {
		return b, fmt.Errorf("no BIOS archive found")
	}

	// Preferred region first, then any option that happens to be present.
	ordered := make([]BIOSOption, 0, len(biosOptions))
	for _, o := range biosOptions {
		if o.Tag == tag {
			ordered = append(ordered, o)
		}
	}
	for _, o := range biosOptions {
		if o.Tag != tag {
			ordered = append(ordered, o)
		}
	}
	for _, o := range ordered {
		if data := findBIOS(archives, o); data != nil {
			b.Main = swapWords(data)
			b.Tag = o.Tag
			break
		}
	}

	b.SFix = findBIOS(archives, sfixROM)
	b.SM1 = findBIOS(archives, sm1ROM)
	b.Zoom = findBIOS(archives, zoomROM)

	// Fall back to anything compiled into the binary.
	if b.Main == nil {
		for _, o := range ordered {
			if data := mem.find(o.CRC, o.File); data != nil {
				b.Main = swapWords(data)
				b.Tag = o.Tag
				b.Source = appendSource(b.Source, "embedded")
				break
			}
		}
	}
	if b.Main == nil {
		if data := mem.find(0, "neopenbios.bin"); data != nil {
			b.Main = swapWords(data)
			b.Tag = "open"
			b.Source = appendSource(b.Source, "embedded open BIOS")
		}
	}
	if b.SFix == nil {
		b.SFix = mem.find(sfixROM.CRC, sfixROM.File)
	}
	if b.SM1 == nil {
		b.SM1 = mem.find(sm1ROM.CRC, sm1ROM.File)
	}
	if b.Zoom == nil {
		b.Zoom = mem.find(zoomROM.CRC, zoomROM.File)
	}
	return b, nil
}

func appendSource(cur, add string) string {
	if cur == "" {
		return add
	}
	return cur + ", " + add
}

// swapWords converts a MAME-stored 16-bit ROM image to big-endian order.
func swapWords(src []byte) []byte {
	out := make([]byte, len(src))
	for i := 0; i+1 < len(src); i += 2 {
		out[i] = src[i+1]
		out[i+1] = src[i]
	}
	return out
}
