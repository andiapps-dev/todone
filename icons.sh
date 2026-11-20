#!/usr/bin/env bash
# Regenerates every app icon from the one source, web/assets/icon.svg
# (a bold split checkmark in brand green, transparent background).
#
#   ./icons.sh
#
# Needs rsvg-convert and ImageMagick (convert). Platform notes:
#  - icon-192/512 are transparent ("any" purpose).
#  - icon-maskable-512 and apple-touch-icon are opaque (navy, the manifest's
#    background colour): iPhones paint transparency black, and Android crops
#    maskable icons to a circle/squircle, so the art sits inside the safe zone.
#  - badge-96 is a white silhouette on transparent, which is what Android's
#    status bar expects for a notification badge.
# Installed apps keep their old icon: Android updates it eventually, an iPhone
# needs the app removed from the Home Screen and added again.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/web"
SRC=assets/icon.svg
OUT=public/icons
BG='#0f172a'
mkdir -p "$OUT"

rsvg-convert -w 512 -h 512 "$SRC" -o "$OUT/icon-512.png"
rsvg-convert -w 192 -h 192 "$SRC" -o "$OUT/icon-192.png"
cp "$SRC" "$OUT/icon.svg"

# Opaque variants: the art at 72% on a solid background.
on_navy() { # size
  local size=$1 art=$(( $1 * 72 / 100 ))
  rsvg-convert -w "$art" -h "$art" "$SRC" | convert -size "${size}x${size}" "xc:$BG" - -gravity center -composite -alpha off -depth 8 "$2"
}
on_navy 512 "$OUT/icon-maskable-512.png"
on_navy 180 "$OUT/apple-touch-icon.png"

# Badge: every colour becomes white.
TMP=$(mktemp --suffix=.svg)
trap 'rm -f "$TMP"' EXIT
sed -E 's/(fill|stroke)="#22c55e"/\1="#ffffff"/g' "$SRC" > "$TMP"
rsvg-convert -w 96 -h 96 "$TMP" -o "$OUT/badge-96.png"
echo "icons written to web/$OUT"
