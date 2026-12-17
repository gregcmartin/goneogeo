package appdata

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func isolateConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, dir)
	}
	if rel, err := filepath.Rel(dir, Dir()); err != nil || !filepath.IsLocal(rel) {
		t.Fatal("expected an isolated config directory")
	}
}

func TestConfigRoundTrip(t *testing.T) {
	isolateConfig(t)
	c := Default()
	c.Resume, c.Upscale = false, 4
	c.Keys["p1.a"] = []string{"Space"}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err != nil || !reflect.DeepEqual(c, got) {
		t.Fatal(got, err)
	}
}

func TestLegacyConfigAndClamping(t *testing.T) {
	isolateConfig(t)
	c := Default()
	if c.Scale != 3 || c.Volume != 90 || c.Upscale != 2 || !c.Resume || c.Keys == nil {
		t.Fatal(c)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{`{"scale":-4,"volume":900}`, `{"upscale":3,"volume":120,"keys":null}`} {
		if err := os.WriteFile(configPath(), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := Load()
		if err != nil || got.Volume != 100 || got.Scale != 3 || got.Upscale != 2 || !got.Resume || got.Keys == nil {
			t.Fatal(got, err)
		}
	}
}

func TestPathsAreDistinctPerSlot(t *testing.T) {
	isolateConfig(t)
	seen := map[string]bool{}
	check := func(p string, err error) {
		t.Helper()
		if err != nil || filepath.Ext(p) != ".state" || seen[p] {
			t.Fatal(p, err)
		}
		seen[p] = true
	}
	for i := 1; i <= 9; i++ {
		check(StatePath("mslug", i))
	}
	check(StatePath("kof98", 1))
	check(ResumePath("mslug", [32]byte{}))
	check(ResumePath("mslug", [32]byte{1}))
}

func TestFailedWritePreservesOldFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old.state")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("write interrupted")
	if err := AtomicWrite(path, func(w io.Writer) error {
		w.Write([]byte("partial"))
		return failure
	}); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
		t.Fatal("old file lost", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal("orphan temp file", files, err)
	}
}
