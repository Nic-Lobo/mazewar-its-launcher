#!/bin/bash
# make-portable.sh – packs Maze War into a self-contained folder (no Cygwin installation needed)
#
# Run in Cygwin, from the folder that contains MazeWar.exe and imlac.exe:
#   bash make-portable.sh "/cygdrive/e/Games/MazeWar-Portable"
#
# Optional: ITS=/path/to/its bash make-portable.sh TARGET   (default: ~/its)

set -e
ITS="${ITS:-$HOME/its}"
DEST="$1"
SRC="$(pwd)"

if [ -z "$DEST" ]; then
  echo "Usage: bash make-portable.sh TARGET_FOLDER"
  echo "Example: bash make-portable.sh \"/cygdrive/e/Games/MazeWar-Portable\""
  exit 1
fi
RUN="$ITS/out/pdp10-ka/run"
EMU="$ITS/tools/sims/BIN/pdp10-ka.exe"
[ -f "$RUN" ] || { echo "ERROR: $RUN is missing (ITS disk not built?)"; exit 1; }
[ -f "$EMU" ] || { echo "ERROR: $EMU is missing (emulator not built?)"; exit 1; }

echo "== Target: $DEST"
mkdir -p "$DEST/emu" "$DEST/its/out/pdp10-ka"

echo "== ITS disk and the files the run file refers to"
cp "$RUN" "$DEST/its/out/pdp10-ka/"
tr -d '\r' < "$RUN" | grep -v '^[[:space:]]*[;#]' | tr ' \t,=' '\n\n\n\n' | sed 's/;.*//' | sort -u |
while read -r f; do
  [ -n "$f" ] || continue
  case "$f" in /*) continue ;; esac
  if [ -f "$ITS/$f" ]; then
    mkdir -p "$DEST/its/$(dirname "$f")"
    cp "$ITS/$f" "$DEST/its/$f"
    echo "   + $f"
  fi
done
[ -f "$ITS/out/pdp10-ka/ssv22.iml" ] && cp "$ITS/out/pdp10-ka/ssv22.iml" "$DEST/its/out/pdp10-ka/"

echo "== PDP-10 emulator and the Cygwin DLLs it needs"
cp "$EMU" "$DEST/emu/"
LIBS="$EMU"
# Cygwin's SDL2 is "sdl2-compat", which loads SDL3 at runtime (invisible to ldd)
for extra in /usr/bin/cygSDL3*.dll; do
  [ -f "$extra" ] && LIBS="$LIBS $extra"
done
{ for l in $LIBS; do
    [ "$l" != "$EMU" ] && echo "$l"
    ldd "$l" | awk '$3 ~ /^\/usr\// {print $3}'
  done; } | sort -u | while read -r d; do
  cp "$d" "$DEST/emu/"
  echo "   + $(basename "$d")"
done

echo "== Launcher and Imlac"
for f in MazeWar.exe imlac.exe README.md LICENSE THIRD_PARTY.md; do
  if [ -f "$SRC/$f" ]; then cp "$SRC/$f" "$DEST/"; echo "   + $f"; else echo "   - $f not found in $SRC"; fi
done
[ -d "$SRC/third_party_licenses" ] && cp -r "$SRC/third_party_licenses" "$DEST/"
[ -f "$ITS/out/pdp10-ka/ssv22.iml" ] && cp "$ITS/out/pdp10-ka/ssv22.iml" "$DEST/" && echo "   + ssv22.iml"

echo
echo "Done. Start $DEST/MazeWar.exe"
echo "The folder runs without Cygwin and can be copied anywhere (e.g. a USB stick)."
