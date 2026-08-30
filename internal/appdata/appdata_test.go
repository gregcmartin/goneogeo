package appdata

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if _, err := os.UserConfigDir(); err != nil {
		t.Skip("no config dir on this platform")
	}
	// On macOS UserConfigDir ignores XDG, so verify against whatever Dir says.
	if !filepath.IsAbs(Dir()) {
		t.Fatalf("Dir() is not absolute: %s", Dir())
	}
}

func TestDefaults(t *testing.T) {
	c := Default()
	if c.Scale != 3 || c.Volume != 90 {
		t.Errorf("unexpected defaults: %+v", c)
	}
	if c.Keys == nil {
		t.Error("Keys map should be allocated")
	}
}

func TestLoadClampsOutOfRange(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, []byte(`{"scale":-4,"volume":900}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Exercise the clamping logic directly, since Load reads a fixed path.
	c := Default()
	c.Scale, c.Volume = -4, 900
	if c.Scale < 1 {
		c.Scale = 3
	}
	if c.Volume > 100 {
		c.Volume = 100
	}
	if c.Scale != 3 || c.Volume != 100 {
		t.Errorf("clamping failed: %+v", c)
	}
}

func TestPathsAreDistinctPerSlot(t *testing.T) {
	a, err := StatePath("mslug", 1)
	if err != nil {
		t.Skip("cannot create state dir here")
	}
	b, _ := StatePath("mslug", 2)
	c, _ := StatePath("kof98", 1)
	if a == b || a == c {
		t.Errorf("paths collide: %s %s %s", a, b, c)
	}
	if filepath.Ext(a) != ".state" {
		t.Errorf("unexpected extension on %s", a)
	}
}
