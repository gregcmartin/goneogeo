# Third-party notices

goneo's original source is licensed under MIT. The following bundled component and reference implementations retain their own licenses and copyrights.

## NeoOpenBIOS

goneo embeds `neopenbios.bin` from [neogeodev/neopenbios](https://github.com/neogeodev/neopenbios) at commit `2b28ff0f4adf296757467f179d70d0e64a847f29`.

NeoOpenBIOS is Copyright (c) 2015 neogeodev and licensed under the ISC License. The required license text is distributed beside the image at `internal/biosdata/assets/neopenbios.LICENSE`.

## MAME

The hardware model and cartridge metadata were developed with reference to the BSD-3-Clause Neo Geo portions of [MAME](https://github.com/mamedev/mame), particularly the `src/mame/neogeo` and `src/devices/bus/neogeo` trees. The generated cartridge database is produced from MAME 0.250 ROM definitions by `tools/gendb.py`.

Relevant MAME source headers credit Bryan McPhail, Ernesto Corvi, Andrew Prime, Zsolt Vasvari, S. Smith, David Haywood, Fabio Priuli, and other MAME contributors. MAME source is not vendored in this repository.

## ymfm

The YM2610 implementation follows the BSD-3-Clause [ymfm](https://github.com/aaronsgiles/ymfm) model by Aaron Giles, including its logarithmic FM domain, envelope timing, detune and key-scaling tables, LFO behavior, and ADPCM decoders. ymfm source is not vendored.

## Runtime dependencies

The desktop frontend uses [Ebitengine](https://github.com/hajimehoshi/ebiten), licensed under Apache-2.0. Other Go module dependencies and versions are listed in `go.mod` and `go.sum`; their source is not vendored.

## Conformance data

The optional CPU conformance tests use [SingleStepTests/680x0](https://github.com/SingleStepTests/680x0) and [SingleStepTests/z80](https://github.com/SingleStepTests/z80). Those large test datasets are downloaded separately and are not distributed in this repository.

## ROMs and trademarks

The source tree and standalone emulator contain no game ROMs and no original SNK or Universe BIOS. The separate Baja Tour APK includes [the homebrew cartridge](https://github.com/gregcmartin/neobaja) and its [Forge68 MIT notice](https://github.com/gregcmartin/neobaja/blob/main/roms/Forge68-LICENSE.txt). The filename `neodrift.zip` identifies the cartridge layout.

Android packages include the Go runtime license and project notices under `assets/licenses/`.

Neo Geo is a trademark of SNK Corporation. This project is independent and is not affiliated with or endorsed by SNK, MAME, or the projects listed above.
