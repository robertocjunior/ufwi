#!/bin/sh
# ufwi installer — https://github.com/robertocjunior/ufwi
#
#   curl -fsSL https://raw.githubusercontent.com/robertocjunior/ufwi/main/install.sh | sh
#
# Optional variables:
#   UFWI_VERSION      version to install (e.g. v0.1.0). Default: the latest.
#   UFWI_INSTALL_DIR  destination folder. Default: ~/.local/bin
#
# What it does: downloads the release archive for your CPU, verifies its
# SHA-256 against the checksums.txt published in the same release, and copies
# the binary to the destination folder. It does not use sudo and does not
# modify your shell files.
set -eu

REPO="robertocjunior/ufwi"
VERSION="${UFWI_VERSION:-latest}"
INSTALL_DIR="${UFWI_INSTALL_DIR:-$HOME/.local/bin}"

info() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
fail() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

# ---- platform ---------------------------------------------------------------
os="$(uname -s)"
[ "$os" = "Linux" ] || fail "ufwi requires Linux (including WSL); detected: $os"

case "$(uname -m)" in
  x86_64 | amd64) arch="amd64" ;;
  aarch64 | arm64) arch="arm64" ;;
  *) fail "unsupported CPU: $(uname -m) (supported: x86_64, arm64)" ;;
esac

asset="ufwi_linux_${arch}.tar.gz"
case "$VERSION" in
  latest) base="https://github.com/$REPO/releases/latest/download" ;;
  *"
"*) fail "UFWI_VERSION must match vX.Y.Z (e.g. v0.1.0)" ;;
  *)
    if ! printf '%s\n' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$'; then
      fail "UFWI_VERSION must match vX.Y.Z (e.g. v0.1.0)"
    fi
    base="https://github.com/$REPO/releases/download/$VERSION"
    ;;
esac

# ---- tools ------------------------------------------------------------------
if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL --proto '=https' --tlsv1.2 -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q --https-only -O "$2" "$1"; }
else
  fail "curl or wget is required"
fi

if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum "$1" | cut -d' ' -f1; }
elif command -v shasum >/dev/null 2>&1; then
  sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
else
  fail "sha256sum or shasum is required to verify the download"
fi

# ---- download and verification ----------------------------------------------
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT INT TERM

info "downloading $asset ($VERSION)"
fetch "$base/$asset" "$tmp/$asset" || fail "could not download $base/$asset"
fetch "$base/checksums.txt" "$tmp/checksums.txt" || fail "could not download checksums.txt"

expected="$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1 }' "$tmp/checksums.txt")"
[ -n "$expected" ] || fail "$asset is not listed in checksums.txt"
actual="$(sha256 "$tmp/$asset")"
[ "$expected" = "$actual" ] || fail "SHA-256 mismatch (expected $expected, got $actual): the download is corrupted or was tampered with"
info "SHA-256 verified"

tar -xzf "$tmp/$asset" -C "$tmp" ufwi || fail "invalid archive"

# ---- installation -----------------------------------------------------------
mkdir -p "$INSTALL_DIR"
# Copy to a temporary name in the same folder and swap it in with one mv: never
# leaves a partial binary, and replaces an old symlink instead of following it.
tmp_bin="$(mktemp "$INSTALL_DIR/.ufwi.tmp.XXXXXX")"
trap 'rm -rf "$tmp" "$tmp_bin"' EXIT INT TERM
cp "$tmp/ufwi" "$tmp_bin"
chmod 0755 "$tmp_bin"
mv -f "$tmp_bin" "$INSTALL_DIR/ufwi"

info "installed: $INSTALL_DIR/ufwi ($("$INSTALL_DIR/ufwi" --version 2>/dev/null || echo "$VERSION"))"

case ":$PATH:" in
  *":$INSTALL_DIR:"*) info "done. Run: ufwi" ;;
  *)
    printf '\n%s is not in your PATH. Add this line to ~/.bashrc (or ~/.zshrc):\n' "$INSTALL_DIR"
    printf '  export PATH="%s:$PATH"\n\n' "$INSTALL_DIR"
    ;;
esac
