// Package romset loads MAME-format Neo Geo cartridge zips.
//
// Files are identified by CRC32 rather than by name, so renamed or
// differently-revisioned sets still assemble correctly, and a clone set
// automatically falls back to its parent zip for shared files.
package romset

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LoadType selects how a file's bytes are placed into a region.
type LoadType int

const (
	LoadRaw      LoadType = iota // straight copy
	LoadWordSwap                 // byte-swap each 16-bit word (68000 program)
	LoadByte                     // interleave every other byte (sprite planes)
	LoadFill                     // fill with a constant
)

// Chunk is a ROM_CONTINUE / ROM_RELOAD / ROM_IGNORE follow-on.
type Chunk struct {
	Op  string
	Off uint32
	Len uint32
}

// Load places one file (or part of one) into a region.
type Load struct {
	Type LoadType
	File string
	CRC  uint32
	Off  uint32
	Len  uint32
	Fill uint8
	More []Chunk
}

// Region is one addressable ROM area of a cartridge.
type Region struct {
	Kind  string // P, S, M, MC, VA, VB, C
	Size  uint32
	Loads []Load
}

// Game is one cartridge definition.
type Game struct {
	Name    string
	Parent  string
	Year    string
	Maker   string
	Desc    string
	Cart    string // MAME cart slot type, which selects the protection
	Regions []Region
}

// Set is an assembled cartridge ready to run.
type Set struct {
	Game *Game
	P    []byte // 68000 program, big-endian
	S    []byte // fix layer tiles
	M    []byte // Z80 program
	MC   []byte // encrypted Z80 program, when the cart has one
	VA   []byte // ADPCM-A samples
	VB   []byte // ADPCM-B samples
	C    []byte // sprite tiles
}

// Lookup returns the database entry for a set name.
func Lookup(name string) *Game { return gameDB[name] }

// Names returns every known set name, sorted.
func Names() []string {
	out := make([]string, 0, len(gameDB))
	for k := range gameDB {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// archive is a searchable zip.
type archive struct {
	path   string
	r      *zip.ReadCloser
	byCRC  map[uint32]*zip.File
	byName map[string]*zip.File
}

func openArchive(path string) (*archive, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	a := &archive{
		path:   path,
		r:      r,
		byCRC:  make(map[uint32]*zip.File, len(r.File)),
		byName: make(map[string]*zip.File, len(r.File)),
	}
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if _, dup := a.byCRC[f.CRC32]; !dup {
			a.byCRC[f.CRC32] = f
		}
		a.byName[strings.ToLower(filepath.Base(f.Name))] = f
	}
	return a, nil
}

func (a *archive) close() {
	if a != nil && a.r != nil {
		a.r.Close()
	}
}

func readAll(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// find locates a file by CRC first, then by name, across the search path.
func find(archives []*archive, crc uint32, name string) ([]byte, error) {
	for _, a := range archives {
		if f, ok := a.byCRC[crc]; ok {
			return readAll(f)
		}
	}
	lname := strings.ToLower(name)
	for _, a := range archives {
		if f, ok := a.byName[lname]; ok {
			return readAll(f)
		}
	}
	return nil, fmt.Errorf("rom %q (crc %08x) not found", name, crc)
}

// place writes src into dst according to the load type.
func place(dst []byte, off uint32, src []byte, t LoadType) {
	switch t {
	case LoadByte:
		// Interleaved: consecutive source bytes land two bytes apart.
		for i, b := range src {
			d := off + uint32(i)*2
			if int(d) >= len(dst) {
				break
			}
			dst[d] = b
		}
	case LoadWordSwap:
		for i := 0; i+1 < len(src); i += 2 {
			d := off + uint32(i)
			if int(d)+1 >= len(dst) {
				break
			}
			dst[d] = src[i+1]
			dst[d+1] = src[i]
		}
	default:
		if int(off) < len(dst) {
			copy(dst[off:], src)
		}
	}
}

// buildRegion assembles one region from its loads.
func buildRegion(r Region, archives []*archive) ([]byte, error) {
	buf := make([]byte, r.Size)
	for _, ld := range r.Loads {
		if ld.Type == LoadFill {
			end := ld.Off + ld.Len
			if int(end) > len(buf) {
				end = uint32(len(buf))
			}
			for i := ld.Off; i < end; i++ {
				buf[i] = ld.Fill
			}
			continue
		}
		data, err := find(archives, ld.CRC, ld.File)
		if err != nil {
			return nil, err
		}
		pos := uint32(0)
		take := func(n uint32) []byte {
			if pos >= uint32(len(data)) {
				return nil
			}
			end := pos + n
			if end > uint32(len(data)) {
				end = uint32(len(data))
			}
			s := data[pos:end]
			pos = end
			return s
		}
		place(buf, ld.Off, take(ld.Len), ld.Type)
		for _, ch := range ld.More {
			switch ch.Op {
			case "cont":
				place(buf, ch.Off, take(ch.Len), ld.Type)
			case "reload":
				n := ch.Len
				if n > uint32(len(data)) {
					n = uint32(len(data))
				}
				place(buf, ch.Off, data[:n], ld.Type)
			case "ignore":
				take(ch.Len)
			}
		}
	}
	return buf, nil
}

// Open loads a cartridge zip. The set name is taken from the file name; the
// parent set's zip in the same directory is used as a fallback for shared
// files, which is how split (non-merged) ROM sets are organised.
func Open(path string) (*Set, error) {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	game := gameDB[name]

	main, err := openArchive(path)
	if err != nil {
		return nil, err
	}
	archives := []*archive{main}
	defer func() {
		for _, a := range archives {
			a.close()
		}
	}()

	if game == nil {
		// Unknown name: try to identify the set from the files it contains.
		if g := identify(main); g != nil {
			game = g
		} else {
			return nil, fmt.Errorf("%s: not a recognised Neo Geo set (and no CRC match in the database)", filepath.Base(path))
		}
	}

	dir := filepath.Dir(path)
	for p := game.Parent; p != ""; {
		pp := filepath.Join(dir, p+".zip")
		if a, err := openArchive(pp); err == nil {
			archives = append(archives, a)
		}
		pg := gameDB[p]
		if pg == nil {
			break
		}
		p = pg.Parent
	}

	set := &Set{Game: game}
	for _, r := range game.Regions {
		data, err := buildRegion(r, archives)
		if err != nil {
			return nil, fmt.Errorf("%s: %s region: %w", game.Name, r.Kind, err)
		}
		switch r.Kind {
		case "P":
			set.P = data
		case "S":
			set.S = data
		case "M":
			set.M = data
		case "MC":
			set.MC = data
		case "VA":
			set.VA = data
		case "VB":
			set.VB = data
		case "C":
			set.C = data
		}
	}
	return set, nil
}

// identify scores every known set against the CRCs present in an archive.
func identify(a *archive) *Game {
	best, bestScore := (*Game)(nil), 0
	for _, g := range gameDB {
		score, total := 0, 0
		for _, r := range g.Regions {
			for _, ld := range r.Loads {
				if ld.Type == LoadFill {
					continue
				}
				total++
				if _, ok := a.byCRC[ld.CRC]; ok {
					score++
				}
			}
		}
		if total > 0 && score == total && score > bestScore {
			best, bestScore = g, score
		}
	}
	return best
}

// FileExists reports whether a path is a readable regular file.
func FileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
