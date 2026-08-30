package crypt

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// The generated tables are the part of the protection code that cannot be
// checked by running a game, because a wrong byte produces plausible-looking
// garbage rather than a crash. These tests re-read MAME's source and compare
// byte for byte, so regenerating never silently corrupts them.
//
// They need ref/ from tools/fetch-testdata.sh and skip without it.

func refFile(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join("..", "..", "ref", name)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Skipf("no %s; run tools/fetch-testdata.sh", name)
	}
	return regexp.MustCompile(`//[^\n]*`).ReplaceAllString(string(b), "")
}

var hexByte = regexp.MustCompile(`0x[0-9a-fA-F]{2}`)

func cTable(t *testing.T, src, name string) []uint8 {
	t.Helper()
	re := regexp.MustCompile(`(?s)static const uint8_t ` + name + `\[256\] =\s*\{(.*?)\};`)
	m := re.FindStringSubmatch(src)
	if m == nil {
		t.Fatalf("table %s not found in MAME source", name)
	}
	var out []uint8
	for _, h := range hexByte.FindAllString(m[1], -1) {
		v, _ := strconv.ParseUint(h[2:], 16, 8)
		out = append(out, uint8(v))
	}
	return out
}

func TestCMCTablesMatchMAME(t *testing.T) {
	src := refFile(t, "prot_cmc.cpp")
	cases := []struct {
		c   string
		go_ *[256]uint8
	}{
		{"kof99_type0_t03", &kof99Type0T03}, {"kof99_type0_t12", &kof99Type0T12},
		{"kof99_type1_t03", &kof99Type1T03}, {"kof99_type1_t12", &kof99Type1T12},
		{"kof99_address_8_15_xor1", &kof99Address815Xor1},
		{"kof99_address_8_15_xor2", &kof99Address815Xor2},
		{"kof99_address_16_23_xor1", &kof99Address1623Xor1},
		{"kof99_address_16_23_xor2", &kof99Address1623Xor2},
		{"kof99_address_0_7_xor", &kof99Address07Xor},
		{"kof2000_type0_t03", &kof2000Type0T03}, {"kof2000_type0_t12", &kof2000Type0T12},
		{"kof2000_type1_t03", &kof2000Type1T03}, {"kof2000_type1_t12", &kof2000Type1T12},
		{"kof2000_address_8_15_xor1", &kof2000Address815Xor1},
		{"kof2000_address_8_15_xor2", &kof2000Address815Xor2},
		{"kof2000_address_16_23_xor1", &kof2000Address1623Xor1},
		{"kof2000_address_16_23_xor2", &kof2000Address1623Xor2},
		{"kof2000_address_0_7_xor", &kof2000Address07Xor},
		{"m1_address_8_15_xor", &m1Address815Xor},
		{"m1_address_0_7_xor", &m1Address07Xor},
	}
	for _, c := range cases {
		want := cTable(t, src, c.c)
		if len(want) != 256 {
			t.Errorf("%s: MAME table has %d entries", c.c, len(want))
			continue
		}
		for i := range want {
			if c.go_[i] != want[i] {
				t.Errorf("%s[%d] = %#02x, MAME has %#02x", c.c, i, c.go_[i], want[i])
				break
			}
		}
	}
	t.Logf("%d CMC tables verified against MAME", len(cases))
}

func TestSMAConfigsMatchMAME(t *testing.T) {
	src := refFile(t, "prot_sma.cpp")
	hex6 := regexp.MustCompile(`0x[0-9a-f]{6}`)
	fns := map[string]string{
		"kof99": "kof99_bankswitch_w", "garou": "garou_bankswitch_w",
		"garouh": "garouh_bankswitch_w", "mslug3": "mslug3_bankswitch_w",
		"mslug3a": "mslug3_bankswitch_w", "kof2000": "kof2000_bankswitch_w",
	}
	for name, fn := range fns {
		cfg := smaConfigs[name]
		if cfg == nil {
			t.Errorf("%s missing from smaConfigs", name)
			continue
		}
		re := regexp.MustCompile(`(?s)void sma_prot_device::` + fn + `\(uint16_t data\)\s*\{(.*?)\n\}`)
		m := re.FindStringSubmatch(src)
		if m == nil {
			t.Fatalf("%s not found in MAME source", fn)
		}
		tbl := regexp.MustCompile(`(?s)bankoffset\[64\] =\s*\{(.*?)\};`).FindStringSubmatch(m[1])
		var want []uint32
		for _, h := range hex6.FindAllString(tbl[1], -1) {
			v, _ := strconv.ParseUint(h[2:], 16, 32)
			want = append(want, uint32(v))
		}
		if len(want) != len(cfg.bankOffs) {
			t.Errorf("%s: %d bank offsets, MAME has %d", name, len(cfg.bankOffs), len(want))
			continue
		}
		for i := range want {
			if cfg.bankOffs[i] != want[i] {
				t.Errorf("%s bankOffs[%d] = %#06x, MAME has %#06x", name, i, cfg.bankOffs[i], want[i])
				break
			}
		}
	}
	t.Logf("%d SMA bank tables verified against MAME", len(fns))
}
