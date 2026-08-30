package romset

import (
	"flag"
	"testing"
)

var cartPath = flag.String("cart", "", "path to a cartridge zip to load")

// TestOpenCart assembles a real cartridge and reports its regions. It is a
// manual smoke test: pass -cart to point it at a zip.
func TestOpenCart(t *testing.T) {
	if *cartPath == "" {
		t.Skip("no -cart given")
	}
	set, err := Open(*cartPath)
	if err != nil {
		t.Fatal(err)
	}
	g := set.Game
	t.Logf("%s (%s, %s) cart=%s", g.Desc, g.Maker, g.Year, g.Cart)
	t.Logf("P=%d S=%d M=%d MC=%d VA=%d VB=%d C=%d",
		len(set.P), len(set.S), len(set.M), len(set.MC), len(set.VA), len(set.VB), len(set.C))
	if len(set.P) >= 8 {
		t.Logf("cart vectors: SSP=%02x%02x%02x%02x PC=%02x%02x%02x%02x",
			set.P[0], set.P[1], set.P[2], set.P[3], set.P[4], set.P[5], set.P[6], set.P[7])
	}

	b, err := LoadBIOS(*cartPath, "", "", nil)
	if err != nil {
		t.Logf("bios: %v", err)
	}
	t.Logf("BIOS from %q tag=%s main=%d sfix=%d sm1=%d zoom=%d",
		b.Source, b.Tag, len(b.Main), len(b.SFix), len(b.SM1), len(b.Zoom))
	if len(b.Main) >= 8 {
		t.Logf("bios vectors: SSP=% x PC=% x", b.Main[0:4], b.Main[4:8])
	}
}

// TestDatabaseSane checks the generated database for obvious damage.
func TestDatabaseSane(t *testing.T) {
	if len(gameDB) < 200 {
		t.Fatalf("database has only %d games", len(gameDB))
	}
	for name, g := range gameDB {
		if g.Name != name {
			t.Errorf("%s: name mismatch %q", name, g.Name)
		}
		var haveP bool
		for _, r := range g.Regions {
			if r.Size == 0 {
				t.Errorf("%s: %s region has zero size", name, r.Kind)
			}
			if r.Kind == "P" {
				haveP = true
			}
			for _, ld := range r.Loads {
				if ld.Type != LoadFill && ld.Len == 0 {
					t.Errorf("%s: %s load %q has zero length", name, r.Kind, ld.File)
				}
			}
		}
		if !haveP {
			t.Errorf("%s: no program region", name)
		}
	}
	t.Logf("%d games in database", len(gameDB))
}
