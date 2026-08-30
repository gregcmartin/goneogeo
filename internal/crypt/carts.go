package crypt

// Scheme describes what a cartridge needs doing to it before it will run.
type Scheme struct {
	// GFX selects the sprite ROM decrypter: "cmc42", "cmc50" or "" for none.
	GFX string
	// GFXKey is the per-game address xor fed to the decrypter.
	GFXKey int
	// SFix rebuilds the fix layer out of the tail of the sprite ROM.
	SFix bool
	// M1 unscrambles the encrypted Z80 program.
	M1 bool
	// SMA names the program scrambler, if any.
	SMA string
	// PCM2 is the ADPCM block size, or 0 when the samples are plain.
	PCM2 int
	// Runtime names a protection chip the cartridge answers at run time.
	Runtime string
	// FixBank is the fix layer line-banking scheme.
	FixBank int
}

// schemes maps MAME's cartridge slot names to what the hardware does.
// Cartridges not listed here either need nothing (plain "rom" carts) or use
// a protection this build does not implement yet.
var schemes = map[string]Scheme{
	// CMC42 encrypted graphics.
	"cmc42_zupapa":   {GFX: "cmc42", GFXKey: 0xbd, SFix: true, FixBank: 1},
	"cmc42_mslug3h":  {GFX: "cmc42", GFXKey: 0xad, SFix: true, FixBank: 1},
	"cmc42_ganryu":   {GFX: "cmc42", GFXKey: 0x07, SFix: true, FixBank: 1},
	"cmc42_s1945p":   {GFX: "cmc42", GFXKey: 0x05, SFix: true, FixBank: 1},
	"cmc42_preisle2": {GFX: "cmc42", GFXKey: 0x9f, SFix: true, FixBank: 1},
	"cmc42_bangbead": {GFX: "cmc42", GFXKey: 0xf8, SFix: true, FixBank: 1},
	"cmc42_nitd":     {GFX: "cmc42", GFXKey: 0xff, SFix: true, FixBank: 1},
	"cmc42_sengoku3": {GFX: "cmc42", GFXKey: 0xfe, SFix: true, FixBank: 1},
	"cmc42_kof99k":   {GFX: "cmc42", GFXKey: 0x00, SFix: true, FixBank: 1},

	// CMC50 encrypted graphics and audio.
	"cmc50_kof2001":  {GFX: "cmc50", GFXKey: 0x1e, SFix: true, M1: true, FixBank: 1},
	"cmc50_kof2000n": {GFX: "cmc50", GFXKey: 0x00, SFix: true, M1: true, FixBank: 2},
	"cmc50_jockeygp": {GFX: "cmc50", GFXKey: 0xac, SFix: true, M1: true, FixBank: 1},

	// SMA scrambled program ROMs.
	"sma_kof99":   {SMA: "kof99", GFX: "cmc42", GFXKey: 0x00, SFix: true, FixBank: 1},
	"sma_garou":   {SMA: "garou", GFX: "cmc42", GFXKey: 0x06, SFix: true, FixBank: 1},
	"sma_garouh":  {SMA: "garouh", GFX: "cmc42", GFXKey: 0x06, SFix: true, FixBank: 1},
	"sma_mslug3":  {SMA: "mslug3", GFX: "cmc42", GFXKey: 0xad, SFix: true, FixBank: 1},
	"sma_mslug3a": {SMA: "mslug3a", GFX: "cmc42", GFXKey: 0xad, SFix: true, FixBank: 1},
	"sma_kof2k":   {SMA: "kof2000", GFX: "cmc50", GFXKey: 0x00, SFix: true, M1: true, FixBank: 2},

	// NEOPCM2 encrypted samples.
	"pcm2_mslug4": {GFX: "cmc50", GFXKey: 0x31, SFix: true, M1: true, PCM2: 8, FixBank: 1},
	"pcm2_ms4p":   {GFX: "cmc50", GFXKey: 0x31, M1: true, PCM2: 8},
	"pcm2_rotd":   {GFX: "cmc50", GFXKey: 0x3f, SFix: true, M1: true, PCM2: 16, FixBank: 1},
	"pcm2_pnyaa":  {GFX: "cmc50", GFXKey: 0x2e, SFix: true, M1: true, PCM2: 4, FixBank: 1},

	// Plain graphics, but the program ROM is shuffled and the cartridge
	// answers a challenge at run time.
	"rom_kof98": {Runtime: "kof98"},

	// These carry no encryption at all; only some protected features depend
	// on a chip we do not emulate, so they are playable as-is.
	"rom_fatfur2": {Runtime: "unemulated"},
	"rom_mslugx":  {Runtime: "unemulated"},
	"rom_vliner":  {Runtime: "unemulated"},
}

// SchemeFor returns the protection scheme for a cartridge slot type and
// whether the type is one this build knows how to handle.
func SchemeFor(cart string) (Scheme, bool) {
	if cart == "rom" || cart == "" {
		return Scheme{}, true
	}
	s, ok := schemes[cart]
	return s, ok
}

// Playable reports whether a cartridge will run even though some protected
// feature is not emulated. Only cartridges whose ROMs are in the clear
// qualify; an undecrypted program ROM cannot run at all.
func (s Scheme) Playable() bool { return s.Runtime == "unemulated" }

// Apply runs the decryption a cartridge needs. The slices are modified in
// place. audio is the plain Z80 region that M1 decryption fills in.
func (s Scheme) Apply(name string, prog, sprites, fixed, audioCrypt, audio, adpcmA []uint8) {
	if s.Runtime == "kof98" {
		KOF98Decrypt(prog)
	}
	if s.SMA != "" {
		SMADecrypt(s.SMA, prog)
	}
	if s.M1 && len(audioCrypt) > 0 {
		CMC50M1Decrypt(audioCrypt, audio)
	}
	switch s.GFX {
	case "cmc42":
		CMC42GfxDecrypt(sprites, s.GFXKey)
	case "cmc50":
		CMC50GfxDecrypt(sprites, s.GFXKey)
	}
	if s.SFix && len(fixed) > 0 {
		SFixDecrypt(sprites, fixed)
	}
	if s.PCM2 != 0 {
		PCM2Decrypt(adpcmA, s.PCM2)
	}
}
