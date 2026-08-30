// Package biosdata provides the freely redistributable system BIOS compiled
// into goneo.
package biosdata

import _ "embed"

// NeoOpenBIOS is an ISC-licensed clean-room Neo Geo BIOS implementation from
// https://github.com/neogeodev/neopenbios, commit 2b28ff0f4adf296757467f179d70d0e64a847f29.
//
//go:embed assets/neopenbios.bin
var neoOpenBIOS []byte

// File is one embedded ROM image.
type File struct {
	Name string
	Data []byte
	CRC  uint32
}

// Files returns the open BIOS bundled with every build.
func Files() []File {
	return []File{{Name: "neopenbios.bin", Data: neoOpenBIOS}}
}
