#!/bin/sh
# Fetch the CPU conformance suites and the MAME sources the generators read.
# Everything lands in ref/ and is about 1.6GB, almost all of it the Z80 tests.
set -e
cd "$(dirname "$0")/.."
mkdir -p ref/m68ktests ref/z80tests

MAME=https://raw.githubusercontent.com/mamedev/mame/mame0250
echo "fetching MAME reference sources..."
curl -sS -o ref/neogeo.cpp     "$MAME/src/mame/neogeo/neogeo.cpp"
curl -sS -o ref/neogeo_spr.cpp "$MAME/src/mame/neogeo/neogeo_spr.cpp"
curl -sS -o ref/neogeo_v.cpp   "$MAME/src/mame/neogeo/neogeo_v.cpp"

echo "fetching the 68000 test suite..."
curl -sS "https://api.github.com/repos/SingleStepTests/680x0/git/trees/main?recursive=1" \
  | grep -o '"path": *"68000/v1/[^"]*"' | sed 's/.*v1\///;s/"//' > ref/m68klist.txt
while IFS= read -r f; do
  [ -s "ref/m68ktests/$f" ] || curl -sS --retry 3 -o "ref/m68ktests/$f" \
    "https://raw.githubusercontent.com/SingleStepTests/680x0/main/68000/v1/$f"
done < ref/m68klist.txt

echo "fetching the Z80 test suite (large)..."
curl -sS "https://api.github.com/repos/SingleStepTests/z80/git/trees/main?recursive=1" \
  | grep -o '"path": *"v1/[^"]*\.json"' | sed 's/.*v1\///;s/"//' > ref/z80list.txt
while IFS= read -r f; do
  [ -s "ref/z80tests/$f" ] && continue
  enc=$(printf '%s' "$f" | sed 's/ /%20/g')
  curl -sS --retry 3 -o "ref/z80tests/$f" \
    "https://raw.githubusercontent.com/SingleStepTests/z80/main/v1/$enc"
done < ref/z80list.txt

echo "done: $(ls ref/m68ktests | wc -l) 68000 files, $(ls ref/z80tests | wc -l) z80 files"
