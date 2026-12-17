# goneo

**A Neo Geo MVS/AES emulator written in Go.** Bring a MAME-format game ZIP and play with the bundled [NeoOpenBIOS](https://github.com/neogeodev/neopenbios). Plug in two gamepads, switch between native pixels and GPU upscaling, and pick up where you left off the next time you launch.

![The same arcade stick rendered by goneo at native resolution, Scale2x and Scale4x, enlarged to equal size](docs/scaling.png)

[Play](#play) · [Android TV](#android-tv) · [Controls](#controls) · [Picture](#picture) · [Save and resume](#save-and-resume) · [Settings](#settings-and-files) · [Compatibility](#compatibility) · [Development](#development)

## Play

For desktop play, build with [Go 1.25 or newer](https://go.dev/dl/). On macOS, install the Xcode Command Line Tools for the desktop frontend.

```sh
git clone https://github.com/gregcmartin/goneogeo.git
cd goneogeo
go build -o goneo ./cmd/goneo
./goneo /path/to/game.zip
```

On Windows, use `go build -o goneo.exe ./cmd/goneo` and run `.\goneo.exe C:\roms\game.zip`.

1. Leave the cartridge zipped. For a split clone set, put its parent ZIP in the same folder.
2. Press **Z** (button A) at the NeoOpenBIOS menu to launch the cartridge.
3. For arcade games, press **5** to insert a coin and **1** or **Enter** to start.

If the current folder has a single recognized cartridge, you can run `./goneo` without a path. To check a set before playing, run `./goneo -info /path/to/game.zip`.

## Android TV

Download one signed APK for **ARMv7 and ARM64**. Both builds support TV remotes, two controllers, stereo sound and save states.

| Download | What opens |
| --- | --- |
| [goneo for Android](https://github.com/gregcmartin/goneogeo/releases/download/android-v1.0.0/goneo-android.apk) | Cartridge library for your own ZIPs |
| [goneo with Baja Tour](https://github.com/gregcmartin/goneogeo/releases/download/android-v1.0.0/goneo-baja-tour.apk) | The [Baja Tour homebrew](https://github.com/gregcmartin/neobaja), ready to race |

Press **Back** for saves, controls and the cartridge library. The two builds share an app ID. See the [TV guide](android/README.md) for installation, Fire OS compatibility, remote controls and build instructions.

## Controls

| Action | Player 1 | Player 2 |
| --- | --- | --- |
| Up / left / down / right | Arrow keys | `I` `J` `K` `L` |
| A / B / C / D | `Z` `X` `C` `V` | `Q` `W` `E` `R` |
| Start | `1` or `Enter` | `2` |
| Select | `3` | `4` |
| Coin | `5` or `Backspace` | `6` |

The first two connected gamepads control players 1 and 2. On a standard controller, use the D-pad or left stick to move. The left, bottom, right and top face buttons map to A, B, C and D respectively.

| Key | Action |
| --- | --- |
| `P` / `F7` | Pause or resume / advance one frame and pause |
| Hold `Tab` | Fast-forward at 4× with audio muted |
| `F5` / `F8` / `F9` | Quick save / load / undo the last manual load |
| `[` / `]` / `F10` | Previous slot / next slot / browse all nine slots |
| `F6` / `F11` / `F12` | Cycle picture modes / toggle full screen / save a PNG |
| `-` / `=` / `M` | Volume down / up / mute |
| `F1` / `F2` / `F3` | Status overlay / service switch / reset |
| `Esc` | Close the save browser or quit the emulator |

## Picture

Press **F6** during play or while paused to compare the three modes shown above. The board draws at 320 × 224. Scale2x uses neighboring pixel colors to smooth diagonal edges, and Scale4x runs the same GPU shader twice.

| Mode | Flag | Screenshot size |
| --- | --- | --- |
| Native | `-upscale 1` | 320 × 224 |
| Scale2x (default) | `-upscale 2` | 640 × 448 |
| Scale4x | `-upscale 4` | 1280 × 896 |

`-scale` sets the initial window size independently of the filter. For a 4× window with the original pixel edges, run `./goneo -scale 4 -upscale 1 /path/to/game.zip`. Screenshots use the selected filter and exclude borders and overlays.

## Save and resume

**Automatic resume is on by default.** During play, goneo updates a separate checkpoint every 30 seconds and on normal exit. Open the same cartridge with the same BIOS to continue. To start fresh without reading or replacing that checkpoint, use `./goneo -resume=false /path/to/game.zip`. Manual saves and backup RAM still work.

**Press F10 to choose a save by thumbnail.** The game pauses while you browse. Use the arrow keys to pick a slot, then press `Enter` to load or `F5` to save. The browser asks for a second `F5` before replacing an occupied slot.

During play, **F5 overwrites the selected slot immediately**. If you load the wrong save, press `F9` to return to the moment before you loaded it.

<details>
<summary>Save compatibility and recovery</summary>

- New saves include the framebuffer, so a paused load shows the exact saved frame. A cartridge and BIOS fingerprint keeps automatic checkpoints separate across revisions.
- Manual slots use the set name. New saves reject a different cartridge or BIOS. Version 1 saves still load by set name and have no thumbnail, so use them with the original files.
- If goneo cannot read a checkpoint, it preserves the file and disables automatic saving for that session. Quit, move the affected `*.resume.state` file out of `states/`, then relaunch to create a new checkpoint.

</details>

## Settings and files

Run `./goneo -keys` for the active bindings and valid key names. To make Scale4x your default and create an editable `config.json`, run `./goneo -upscale 4 -write-config`. Edit `keys` to remap controls or set `integer_zoom` to `true` for whole multiples of the native resolution.

| Platform | Data directory |
| --- | --- |
| macOS | `~/Library/Application Support/goneo` |
| Windows | `%AppData%\goneo` |

The startup log prints the exact path. Back up `states/` for snapshots and `nvram/` for cartridge memory, including high scores and arcade settings. PNG captures go in `screenshots/`.

## Compatibility

Run `./goneo -list` to inspect the cartridge database. **237 of 280** definitions have a supported loading path. A `!` marks an unsupported protection scheme. This count describes loader coverage, and individual games may still have issues.

- **Cartridges.** The loader uses CRC32 to identify ROMs even when files have been renamed. NEO-PVC and KOF2002-family program scrambling are missing. Fatal Fury 2, Metal Slug X and V-Liner have incomplete protection support. Memory cards and bootleg sets are outside the current scope.
- **BIOS.** The built-in BIOS works on its own. To use your own firmware, run `./goneo -bios /path/to/neogeo.zip -region us /path/to/game.zip`. The loader searches the explicit BIOS archive, a neighboring `neogeo.zip`, and the game ZIP before using embedded firmware. It generates a fallback font and sprite shrink table when needed.
- **Platforms.** Desktop builds target macOS and Windows on Arm64 and x86-64. The [Android TV app](android) supports ARMv7 and ARM64 starting at API 23. The headless core cross-compiles for Linux Arm64. The [Pi Zero 2 W](https://www.raspberrypi.com/products/raspberry-pi-zero-2-w/) offers OpenGL ES 2.0, below [Ebitengine’s graphics requirements](https://ebitengine.org/en/documents/2.6.html). The current desktop frontend does not support hardware acceleration on that board.

## Development

The [board scheduler](internal/neogeo/system.go) runs the [68000](internal/m68k) and [Z80](internal/z80) alongside the [YM2610](internal/ym2610) sound chip. The [video core](internal/neogeo/video.go) decodes sprite bitplanes once at cartridge load and renders one scanline at a time. The [desktop frontend](internal/frontend) handles input, audio playback, display scaling and saves.

```sh
make                  # Build for the host
make verify           # Check BIOS assets, run tests and build
make release          # Build both architectures for macOS and Windows on a Mac
make macos-universal  # Also combine the Mac binaries with lipo
make android          # Build the standalone ARM Android TV APK
make android-baja     # Package Baja Tour from a sibling neobaja checkout
```

### Sprite benchmark

On an Apple M5 Max with Go 1.27.5, median time per frame went from **1.36 ms to 0.33 ms** across three runs of the same benchmark against [the original release](https://github.com/gregcmartin/goneogeo/commit/89f05df67de1d5661d65e2983c55a79ccd520858) and the refactored renderer. The benchmark draws 96 overlapping sprite strips with zero per-frame allocations. It excludes CPU emulation, sound and window presentation.

```sh
go test ./internal/neogeo -run '^$' -bench '^BenchmarkSpriteFrame$' -benchmem -count=3
```

### Cartridge tests

The normal test suite needs no game ROMs. This optional test boots a local cartridge with the built-in BIOS and checks the screen after 600 frames.

```sh
go test ./internal/neogeo -run '^TestBootEmbedded$' -count=1 -v \
  -args -cart /absolute/path/to/game.zip -frames 600
```

When reporting a problem, include the set name, BIOS tag, goneo version and steps to reproduce. Keep ROMs, firmware, save files and personal paths out of public reports.

The optional CPU conformance suites use external test data. Fetch it with [tools/fetch-testdata.sh](tools/fetch-testdata.sh), then run `make conformance`.

## License

goneo is [MIT licensed](LICENSE). NeoOpenBIOS is distributed under the [ISC license](internal/biosdata/assets/neopenbios.LICENSE). See the [firmware source and checksum](internal/biosdata/assets/README.md) and [third-party notices](NOTICE.md).

The source tree and standalone emulator contain no game ROMs or proprietary BIOS images. The optional Baja Tour APK includes that homebrew and its SDK notice. Use only games and firmware you have the right to use. Neo Geo is a trademark of SNK Corporation. This project is independent of SNK.
