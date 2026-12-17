package main

import (
	"os"
	"testing"
)

func TestAutoSelectSingleCartridge(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct{ add, want string }{
		{"NEOGEO.ZIP", ""},
		{"other.zip", "other.zip"},
		{"mslug.zip", "mslug.zip"},
		{"kof98.zip", ""},
	} {
		if err := os.WriteFile(tc.add, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if got := findCartridge(); got != tc.want {
			t.Fatalf("added %s, selected %q, want %q", tc.add, got, tc.want)
		}
	}
}
