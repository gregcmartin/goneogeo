// Package appdata locates where goneo keeps its settings, save states,
// cartridge memory and screenshots, and reads and writes the config file.
package appdata

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Config is everything goneo remembers between runs.
type Config struct {
	Scale       int    `json:"scale"`
	Upscale     int    `json:"upscale"`
	Resume      bool   `json:"resume"`
	Fullscreen  bool   `json:"fullscreen"`
	Volume      int    `json:"volume"` // 0-100
	Muted       bool   `json:"muted"`
	Region      string `json:"region"`
	BIOSPath    string `json:"bios_path"`
	IntegerZoom bool   `json:"integer_zoom"`

	// Keys maps an action to a list of key names. Run with -keys to see the
	// action names and the defaults.
	Keys map[string][]string `json:"keys"`
}

// Default returns the settings a fresh install starts from.
func Default() Config {
	return Config{Scale: 3, Upscale: 2, Resume: true, Volume: 90, Keys: map[string][]string{}}
}

// Dir is the per-user directory goneo stores everything in.
func Dir() string {
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "goneo")
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".goneo")
	}
	return ".goneo"
}

func configPath() string { return filepath.Join(Dir(), "config.json") }

// Load reads the config, falling back to defaults for anything missing. A
// malformed file is reported but never fatal.
func Load() (Config, error) {
	c := Default()
	b, err := os.ReadFile(configPath())
	if err != nil {
		if os.IsNotExist(err) {
			return c, nil
		}
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return Default(), err
	}
	if !ValidUpscale(c.Upscale) {
		c.Upscale = Default().Upscale
	}
	if c.Scale < 1 {
		c.Scale = 3
	}
	if c.Volume < 0 {
		c.Volume = 0
	}
	if c.Volume > 100 {
		c.Volume = 100
	}
	if c.Keys == nil {
		c.Keys = map[string][]string{}
	}
	return c, nil
}

func ValidUpscale(n int) bool { return n == 1 || n == 2 || n == 4 }

// AtomicWrite replaces path only after the entire file was written and
// closed. Unique temporary files stay on the same volume as the target.
func AtomicWrite(path string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Save writes the config back, creating the directory if needed.
func (c Config) Save() error {
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(configPath(), func(w io.Writer) error {
		_, err := w.Write(append(b, '\n'))
		return err
	})
}

// sub returns a subdirectory, creating it on demand.
func sub(name string) (string, error) {
	p := filepath.Join(Dir(), name)
	return p, os.MkdirAll(p, 0o755)
}

// StatePath is where save state slot n for a cartridge lives.
func StatePath(game string, slot int) (string, error) {
	d, err := sub("states")
	if err != nil {
		return "", err
	}
	if slot < 1 || slot > 9 {
		return "", fmt.Errorf("invalid slot %d", slot)
	}
	return filepath.Join(d, fmt.Sprintf("%s.%d.state", game, slot)), nil
}

// ResumePath separates automatic checkpoints from all nine manual slots.
// Homebrew revisions can share a set name, but cannot share machine state.
func ResumePath(game string, id [32]byte) (string, error) {
	d, err := sub("states")
	if err != nil {
		return "", err
	}
	return filepath.Join(d, fmt.Sprintf("%s.%x.resume.state", game, id[:8])), nil
}

// NVRAMPath is where a cartridge's backup RAM is kept.
func NVRAMPath(game string) (string, error) {
	d, err := sub("nvram")
	if err != nil {
		return "", err
	}
	return filepath.Join(d, game+".nv"), nil
}

// ScreenshotPath is where a screenshot goes.
func ScreenshotPath(name string) (string, error) {
	d, err := sub("screenshots")
	if err != nil {
		return "", err
	}
	return filepath.Join(d, name), nil
}
