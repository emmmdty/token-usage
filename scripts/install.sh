#!/bin/sh
# token-usage installer: downloads the latest release binary from GitHub
# Releases, verifies its sha256 checksum, and installs it locally.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/emmmdty/token-usage/main/scripts/install.sh | sh
#
# Environment:
#   TOKEN_USAGE_INSTALL_DIR   target directory (default: ~/.local/bin)
#   TOKEN_USAGE_VERSION       install a specific version, e.g. v0.7.0
set -eu

REPO="emmmdty/token-usage"
INSTALL_DIR="${TOKEN_USAGE_INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${TOKEN_USAGE_VERSION:-}"

err() { printf 'install.sh: %s\n' "$1" >&2; exit 1; }

need() { command -v "$1" >/dev/null 2>&1 || err "required tool not found: $1"; }

fetch() { # fetch <url> <outfile>
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL "$1" -o "$2"
    else
        wget -qO "$2" "$1"
    fi
}

need uname
need mktemp
command -v curl >/dev/null 2>&1 || command -v wget >/dev/null 2>&1 ||
    err "required tool not found: curl or wget"
command -v sha256sum >/dev/null 2>&1 || command -v shasum >/dev/null 2>&1 ||
    err "required tool not found: sha256sum or shasum"

os=$(uname -s)
case "$os" in
    Linux) os="linux" ;;
    Darwin) os="darwin" ;;
    *) err "unsupported OS: $os" ;;
esac

arch=$(uname -m)
case "$arch" in
    x86_64|amd64) arch="amd64" ;;
    aarch64|arm64) arch="arm64" ;;
    *) err "unsupported architecture: $arch" ;;
esac

if [ -z "$VERSION" ]; then
    # Resolve the latest tag via the releases/latest redirect (no API rate
    # limits, unlike the GitHub REST API for unauthenticated clients).
    if command -v curl >/dev/null 2>&1; then
        VERSION=$(curl -fsSI -o /dev/null -w '%{redirect_url}' \
            "https://github.com/$REPO/releases/latest" | tr -d '\r' | sed 's|.*/tag/||')
    else
        VERSION=$(wget -q -S --spider -O /dev/null \
            "https://github.com/$REPO/releases/latest" 2>&1 |
            tr -d '\r' |
            sed -n 's|^ *[Ll]ocation: .*tag/\([^[:space:]]*\).*$|\1|p' | tail -1)
    fi
    [ -n "$VERSION" ] || err "could not determine the latest release"
fi
case "$VERSION" in
    *[!A-Za-z0-9._-]*|"") err "invalid release version: $VERSION" ;;
esac

asset="token-usage_${os}_${arch}"
base="https://github.com/$REPO/releases/download/$VERSION"
tmpdir=$(mktemp -d)
staged=""
cleanup() {
    rm -rf "$tmpdir"
    if [ -n "$staged" ]; then
        rm -f "$staged"
    fi
}
trap cleanup EXIT INT TERM HUP

printf 'Installing token-usage %s (%s/%s) -> %s\n' "$VERSION" "$os" "$arch" "$INSTALL_DIR"
fetch "$base/$asset" "$tmpdir/$asset"
fetch "$base/checksums.txt" "$tmpdir/checksums.txt"

# Verify the checksum before trusting the binary.
if command -v sha256sum >/dev/null 2>&1; then
    hasher=sha256sum
else
    need shasum
    hasher="shasum -a 256"
fi
want=$(awk -v asset="$asset" '
    {
        sub(/\r$/, "")
        name = $2
        sub(/^\*/, "", name)
        sub(/^\.\//, "", name)
        if (name == asset) {
            print tolower($1)
            exit
        }
    }
' "$tmpdir/checksums.txt")
case "$want" in
    *[!0-9a-f]*|"") err "invalid or missing checksum entry for $asset" ;;
esac
[ "${#want}" -eq 64 ] || err "invalid checksum length for $asset"
got=$($hasher "$tmpdir/$asset" | awk '{print tolower($1)}')
[ "$want" = "$got" ] || err "checksum mismatch for $asset (want $want, got $got)"

mkdir -p "$INSTALL_DIR"
install_target="$INSTALL_DIR/token-usage"
# Stage inside INSTALL_DIR so the final mv is atomic on the same filesystem
# (avoids ETXTBSY or partial overwrites when /tmp is tmpfs).
staged=$(mktemp "$INSTALL_DIR/.token-usage.XXXXXX")
cp "$tmpdir/$asset" "$staged"
chmod 0755 "$staged"
mv -f "$staged" "$install_target"
staged=""

case ":$PATH:" in
    *":$INSTALL_DIR:"*) ;;
    *) printf 'Note: %s is not on your PATH. Add it to your shell profile.\n' "$INSTALL_DIR" ;;
esac
printf 'Done. Run: token-usage --help\n'
