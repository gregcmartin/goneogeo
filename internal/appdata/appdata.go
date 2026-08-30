// Package appdata locates where goneo keeps its settings, save states,
// cartridge memory and screenshots, and reads and writes the config file.
package appdata

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config is everything goneo remembers between runs.
type Config struct {
	Scale       int    `json:"scale"`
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
	return Config{Scale: 3, Volume: 90, Keys: map[string][]string{}}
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

// Save writes the config back, creating the directory if needed.
func (c Config) Save() error {
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath(), append(b, '\n'), 0o644)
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
	return filepath.Join(d, game+"."+string(rune('0'+slot))+".state"), nil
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
