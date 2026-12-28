#!/usr/bin/env bash
# Regenerates every app icon from the one source, web/assets/icon.svg
# (a checkbox with the tick breaking out of it, brand green, transparent background).
#
#   ./icons.sh
#
# Needs rsvg-convert and ImageMagick (convert). Platform notes:
#  - icon-192/512 are transparent ("any" purpose).
#  - icon-maskable-512 and apple-touch-icon are opaque (navy, the manifest's
#    background colour): iPhones paint transparency black, and Android crops
#    maskable icons to a circle/squircle, so the art sits inside the safe zone.
#  - badge-96 is a white silhouette on transparent (assets/badge.svg), which is what Android's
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

# Opaque variants: the art on a solid background, as large as the platform allows.
# Maskable icons are cropped by the launcher (a circle at worst), so 80%;
# iPhone only rounds the corners, so the art can be bigger there.
on_navy() { # size percent outfile
  local size=$1 art=$(( $1 * $2 / 100 ))
  rsvg-convert -w "$art" -h "$art" "$SRC" | convert -size "${size}x${size}" "xc:$BG" - -gravity center -composite -alpha off -depth 8 "$3"
}
on_navy 512 80 "$OUT/icon-maskable-512.png"
on_navy 180 86 "$OUT/apple-touch-icon.png"

# Badge: its own single-colour drawing (web/assets/badge.svg): Android only uses the shape.
rsvg-convert -w 96 -h 96 assets/badge.svg -o "$OUT/badge-96.png"
# The browser extension's toolbar icons (web/public/extension).
mkdir -p public/extension/icons
for n in 16 32 48 128; do rsvg-convert -w $n -h $n "$SRC" -o "public/extension/icons/icon-$n.png"; done
# The dev instance (todone-dev) wears a red tick so it is never mistaken for the real app. Same drawing, one
# colour changed; the server swaps these in for the normal icons when it runs as dev (internal/devskin).
DEV="$OUT/dev"
mkdir -p "$DEV"
DEVSRC="$(mktemp --suffix=.svg)"
trap 'rm -f "$DEVSRC"' EXIT
sed 's/#22c55e/#ef4444/g' "$SRC" > "$DEVSRC"
cp "$DEVSRC" "$DEV/icon.svg"
rsvg-convert -w 512 -h 512 "$DEVSRC" -o "$DEV/icon-512.png"
rsvg-convert -w 192 -h 192 "$DEVSRC" -o "$DEV/icon-192.png"
# The extension served by the dev instance wears the red tick too (its zip swaps these in: internal/api/capture.go).
mkdir -p public/extension/icons/dev
for n in 16 32 48 128; do rsvg-convert -w $n -h $n "$DEVSRC" -o "public/extension/icons/dev/icon-$n.png"; done
SRC="$DEVSRC" # on_navy reads $SRC
on_navy 512 80 "$DEV/icon-maskable-512.png"
on_navy 180 86 "$DEV/apple-touch-icon.png"

echo "icons written to web/$OUT and web/public/extension/icons"
