// Command goneo is a Neo Geo (MVS/AES) emulator.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gregcmartin/goneogeo/internal/appdata"
	"github.com/gregcmartin/goneogeo/internal/biosdata"
	"github.com/gregcmartin/goneogeo/internal/crypt"
	"github.com/gregcmartin/goneogeo/internal/frontend"
	"github.com/gregcmartin/goneogeo/internal/neogeo"
	"github.com/gregcmartin/goneogeo/internal/romset"
)

// version is stamped by the build.
var version = "dev"

func main() {
	cfg, cfgErr := appdata.Load()

	var (
		biosPath   = flag.String("bios", cfg.BIOSPath, "path to a BIOS zip (default: neogeo.zip beside the game, then the game zip itself, then the built-in BIOS)")
		region     = flag.String("region", cfg.Region, "BIOS region tag, e.g. us, japan, euro, asia-mv1c (default: whichever is present)")
		scale      = flag.Int("scale", cfg.Scale, "initial window scale")
		upscale    = flag.Int("upscale", cfg.Upscale, "pixel art upscaling: 1 (native), 2 or 4")
		resume     = flag.Bool("resume", cfg.Resume, "restore and automatically save progress (-resume=false for a clean session)")
		fullscreen = flag.Bool("fullscreen", cfg.Fullscreen, "start full screen")
		volume     = flag.Int("volume", cfg.Volume, "audio volume, 0 to 100")
		list       = flag.Bool("list", false, "list every supported cartridge and exit")
		showVer    = flag.Bool("version", false, "print the version and exit")
		info       = flag.Bool("info", false, "describe the cartridge and exit without running it")
		showKeys   = flag.Bool("keys", false, "print the key bindings and exit")
		writeCfg   = flag.Bool("write-config", false, "write a config file with the current settings and exit")
	)
	flag.Usage = usage
	flag.Parse()

	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "goneo: ignoring unreadable config: %v\n", cfgErr)
	}
	cfg.Scale, cfg.Fullscreen, cfg.Volume = *scale, *fullscreen, *volume
	cfg.Region, cfg.BIOSPath = *region, *biosPath
	if !appdata.ValidUpscale(*upscale) {
		fmt.Fprintln(os.Stderr, "goneo: -upscale must be 1, 2 or 4")
		os.Exit(2)
	}
	cfg.Upscale, cfg.Resume = *upscale, *resume
	cfg.Volume = min(100, max(0, cfg.Volume))

	if *showVer {
		fmt.Printf("goneo %s\n", version)
		return
	}
	if *list {
		listGames()
		return
	}
	if *showKeys {
		fmt.Printf("key bindings (edit %s to change them):\n\n%s\n",
			filepath.Join(appdata.Dir(), "config.json"), frontend.Bindings(cfg))
		fmt.Printf("valid key names:\n  %s\n", strings.Join(frontend.KeyNames(), " "))
		return
	}
	if *writeCfg {
		if err := cfg.Save(); err != nil {
			fmt.Fprintln(os.Stderr, "goneo:", err)
			os.Exit(1)
		}
		fmt.Printf("wrote %s\n", filepath.Join(appdata.Dir(), "config.json"))
		return
	}

	path := flag.Arg(0)
	if path == "" {
		if p := findCartridge(); p != "" {
			path = p
			fmt.Fprintf(os.Stderr, "goneo: no cartridge given, using %s\n", filepath.Base(p))
		} else {
			usage()
			os.Exit(2)
		}
	}
	if err := run(path, cfg, *info); err != nil {
		fmt.Fprintln(os.Stderr, "goneo:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `goneo %s - a Neo Geo emulator

usage: goneo [options] <game.zip>

With no arguments it selects a single cartridge in the current directory.
ROM sets are MAME format; files are matched by CRC so renamed
sets still work.

Controls
  arrows / ZXCV      player 1 stick and buttons A B C D
  IJKL / QWER        player 2
  1 / 2              start          3 / 4  select
  5 / 6              insert coin    F2     service switch

  F5 / F8            save / load state    [ ]  change slot
  F6                 cycle native/2x/4x   F7   advance one frame
  F9                 undo last load       F10  state browser
  F3                 reset                F12  screenshot
  - / = / M          volume down / up / mute
  P                  pause                Tab  fast forward
  F1                 toggle status        F11  full screen
  Esc                quit

Gamepads are picked up automatically; the first two drive players 1 and 2.
Run with -keys to see or change the bindings.

Options
`, version)
	flag.PrintDefaults()
}

func listGames() {
	names := romset.Names()
	sort.Strings(names)
	for _, n := range names {
		g := romset.Lookup(n)
		mark := " "
		if _, ok := crypt.SchemeFor(g.Cart); !ok {
			mark = "!"
		}
		fmt.Printf("%s %-12s %-4s %-22s %s\n", mark, g.Name, g.Year, g.Maker, g.Desc)
	}
	cov := romset.Survey(func(cart string) bool {
		_, ok := crypt.SchemeFor(cart)
		return ok
	})
	fmt.Printf("\n%d of %d cartridges supported; those marked ! use a protection\n"+
		"scheme this build does not implement:\n", cov.Supported, cov.Total)
	var carts []string
	for cart := range cov.Unhandled {
		carts = append(carts, cart)
	}
	sort.Strings(carts)
	for _, cart := range carts {
		fmt.Printf("  %-16s %d set(s)\n", cart, len(cov.Unhandled[cart]))
	}
}

// findCartridge picks a plausible game zip out of the working directory.
func findCartridge() string {
	entries, err := os.ReadDir(".")
	if err != nil {
		return ""
	}
	var candidates, known []string
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".zip") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if strings.EqualFold(name, "neogeo") {
			continue // that is the BIOS set, not a game
		}
		if romset.Lookup(name) != nil {
			known = append(known, e.Name())
		}
		candidates = append(candidates, e.Name())
	}
	if len(known) == 1 {
		return known[0]
	}
	if len(candidates) == 1 {
		return candidates[0]
	}
	return ""
}

func run(path string, cfg appdata.Config, infoOnly bool) error {
	neogeo.Warnf = func(format string, args ...any) {
		fmt.Fprintf(os.Stderr, "goneo: warning: "+format+"\n", args...)
	}

	set, err := romset.Open(path)
	if err != nil {
		return err
	}
	g := set.Game

	embedded := make([]romset.MemFile, 0, 8)
	for _, f := range biosdata.Files() {
		embedded = append(embedded, romset.MemFile{Name: f.Name, Data: f.Data, CRC: f.CRC})
	}

	bios, err := romset.LoadBIOS(path, cfg.BIOSPath, cfg.Region, embedded)
	if err != nil && len(bios.Main) == 0 {
		return fmt.Errorf("no BIOS found: %w", err)
	}

	// Fill in the two data-only ROMs if the set did not provide them.
	generated := []string{}
	if len(bios.Zoom) == 0 {
		bios.Zoom = neogeo.GenerateZoomTable()
		generated = append(generated, "shrink table")
	}
	if len(bios.SFix) == 0 {
		bios.SFix = neogeo.GenerateFixFont()
		generated = append(generated, "BIOS font")
	}

	fmt.Printf("goneo %s\n", version)
	fmt.Printf("  cartridge : %s (%s, %s)\n", g.Desc, g.Maker, g.Year)
	fmt.Printf("  hardware  : %s\n", cartDescription(g.Cart))
	fmt.Printf("  BIOS      : %s from %s\n", bios.Tag, bios.Source)
	if len(generated) > 0 {
		fmt.Printf("  generated : %s\n", strings.Join(generated, ", "))
	}
	fmt.Printf("  ROM sizes : P=%s S=%s M=%s V=%s C=%s\n",
		size(len(set.P)), size(len(set.S)), size(len(set.M)),
		size(len(set.VA)+len(set.VB)), size(len(set.C)))

	sys, err := neogeo.Build(set, bios, neogeo.Config{Region: cfg.Region})
	if err != nil {
		return err
	}
	if infoOnly {
		return nil
	}
	fmt.Printf("  data      : %s\n", appdata.Dir())
	return frontend.Run(sys, frontend.Options{Title: g.Desc, Game: g.Name, Config: cfg})
}

func cartDescription(cart string) string {
	switch {
	case cart == "rom" || cart == "":
		return "standard cartridge"
	case strings.HasPrefix(cart, "sma_"):
		return "SMA scrambled program + CMC42 graphics"
	case strings.HasPrefix(cart, "cmc42_"):
		return "CMC42 encrypted graphics"
	case strings.HasPrefix(cart, "cmc50_"):
		return "CMC50 encrypted graphics and audio"
	case strings.HasPrefix(cart, "pcm2_"):
		return "CMC50 graphics + PCM2 encrypted samples"
	case strings.HasPrefix(cart, "pvc_"):
		return "NEO-PVC protection"
	case strings.HasPrefix(cart, "k2k2_"):
		return "KOF2002 style protection"
	case strings.HasPrefix(cart, "boot_"):
		return "bootleg"
	}
	return cart
}

func size(n int) string {
	switch {
	case n == 0:
		return "-"
	case n >= 1<<20:
		return fmt.Sprintf("%dM", n>>20)
	case n >= 1<<10:
		return fmt.Sprintf("%dK", n>>10)
	}
	return fmt.Sprintf("%d", n)
}
