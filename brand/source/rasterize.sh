#!/usr/bin/env bash
# Renders the PNG icons from brand/servera-icon.svg with headless Chrome (no other tools needed).
# Run after mark.py, from the repository root. CHROME overrides the browser's path.
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
chrome="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
command -v "$chrome" >/dev/null 2>&1 || [ -x "$chrome" ] || { echo "Chrome not found; set CHROME" >&2; exit 1; }
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

render() { # size output
  local size="$1" out="$2"
  printf '<!doctype html><style>html,body{margin:0;background:transparent}img{display:block;width:%spx;height:%spx}</style><img src="file://%s">' \
    "$size" "$size" "$root/brand/servera-icon.svg" >"$work/page.html"
  "$chrome" --headless=new --disable-gpu --hide-scrollbars --allow-file-access-from-files \
    --default-background-color=00000000 --force-device-scale-factor=1 \
    --window-size="$size,$size" --screenshot="$out" "file://$work/page.html" >/dev/null 2>&1
  echo "wrote ${out#"$root/"}"
}

render 1024 "$root/brand/servera-icon-1024.png"
render 512 "$root/web/public/icon-512.png"
render 192 "$root/web/public/icon-192.png"
render 180 "$root/web/public/apple-touch-icon.png"
