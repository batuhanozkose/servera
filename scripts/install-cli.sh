#!/bin/sh
# Installs the servera CLI (with its MCP server for AI agents) from GitHub releases, checking its
# SHA-256 against the release's checksums. A Servera installation serves this script at
# /cli/install.sh with its own version and address filled in, so the CLI matches the server:
#
#   curl -fsSL https://servera.example.com/cli/install.sh | sh
#
# SERVERA_CLI_DIR chooses where it goes (default: /usr/local/bin when writable, else ~/.local/bin).
set -eu

VERSION="__SERVERA_VERSION__" # filled in by the server; a placeholder means: the newest release
URL="__SERVERA_URL__"
REPO="tayfunerbilen/servera"

fail() {
  echo "servera install: $*" >&2
  exit 1
}
need() { command -v "$1" >/dev/null 2>&1 || fail "needs $1"; }
need curl
need tar
need uname

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  linux | darwin) ;;
  *) fail "no installer for $os; download servera from https://github.com/$REPO/releases (Windows: the .zip)" ;;
esac
arch=$(uname -m)
case "$arch" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) fail "no build for $arch" ;;
esac

# A server built from a commit (not a release) installs the newest release, prereleases included.
case "$VERSION" in
  v[0-9]*) ;;
  *)
    VERSION=$(curl -fsSL "https://api.github.com/repos/$REPO/releases?per_page=1" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)
    [ -n "$VERSION" ] || fail "could not find a release of $REPO"
    ;;
esac

name="servera_${VERSION}_${os}_${arch}"
base="https://github.com/$REPO/releases/download/$VERSION"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM
echo "Downloading servera $VERSION for $os/$arch"
curl -fsSL "$base/$name.tar.gz" -o "$tmp/$name.tar.gz" || fail "no $name.tar.gz in release $VERSION"
curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt" || fail "no checksums in release $VERSION"
want=$(grep " $name.tar.gz\$" "$tmp/checksums.txt" | cut -d' ' -f1)
[ -n "$want" ] || fail "$name.tar.gz is not in the release's checksums"
if command -v sha256sum >/dev/null 2>&1; then
  got=$(sha256sum "$tmp/$name.tar.gz" | cut -d' ' -f1)
else
  got=$(shasum -a 256 "$tmp/$name.tar.gz" | cut -d' ' -f1)
fi
[ "$got" = "$want" ] || fail "checksum mismatch for $name.tar.gz: refusing to install it"
tar -xzf "$tmp/$name.tar.gz" -C "$tmp"

dir=${SERVERA_CLI_DIR:-}
if [ -z "$dir" ]; then
  if [ -w /usr/local/bin ]; then dir=/usr/local/bin; else dir="$HOME/.local/bin"; fi
fi
mkdir -p "$dir"
install -m 0755 "$tmp/$name/servera" "$dir/servera" 2>/dev/null || cp "$tmp/$name/servera" "$dir/servera"
chmod 0755 "$dir/servera"
echo "Installed $dir/servera ($VERSION)"
case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "Add $dir to your PATH: export PATH=\"$dir:\$PATH\"" ;;
esac
case "$URL" in
  http*) echo "Next: servera login $URL" ;;
  *) echo "Next: servera login https://your-servera" ;;
esac
