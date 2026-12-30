#!/bin/sh
# Render the Dockhand brand assets from the hand-authored SVG sources.
#
# Rendering uses headless Chrome (no rsvg/ImageMagick needed on macOS) with a
# transparent background, then sips for the downscales.
set -eu

cd "$(dirname "$0")"
ROOT=$(cd ../.. && pwd)
CHROME=${CHROME:-"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# App icon: 1024×1024 RGBA, transparent corners.
"$CHROME" --headless=new --disable-gpu --hide-scrollbars \
  --force-device-scale-factor=1 --window-size=1024,1024 \
  --default-background-color=00000000 \
  --screenshot="$TMP/icon.png" "file://$PWD/icon.svg" >/dev/null 2>&1
cp "$TMP/icon.png" "$ROOT/resources/icon.png"
sips --resampleHeightWidth 512 512 "$TMP/icon.png" --out icon-512.png >/dev/null
sips --resampleHeightWidth 256 256 "$TMP/icon.png" --out icon-256.png >/dev/null

# Horizontal lockups at 2x (2400×640).
for name in logo logo-light; do
  "$CHROME" --headless=new --disable-gpu --hide-scrollbars \
    --force-device-scale-factor=2 --window-size=1200,320 \
    --default-background-color=00000000 \
    --screenshot="$name.png" "file://$PWD/$name.svg" >/dev/null 2>&1
done

echo "rendered resources/icon.png, docs/branding/icon-{512,256}.png, logo.png, logo-light.png"
