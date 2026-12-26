#!/bin/sh
# Generate Scoop (Windows) and Winget manifest snippets from a release tag and
# checksums.txt file.
#
# Usage:
#   ./scripts/gen-manifests.sh v0.19.0 path/to/checksums.txt [out-dir]
set -eu

if [ "$#" -lt 2 ]; then
    echo "Usage: $0 <tag> <checksums.txt> [out-dir]" >&2
    exit 1
fi

TAG="$1"
CHECKSUMS="$2"
OUT_DIR="${3:-./packaging-out}"
VER="${TAG#v}"
REPO="emmmdty/token-usage"
BASE="https://github.com/$REPO/releases/download/$TAG"

lookup_sha() {
    asset="$1"
    awk -v target="$asset" '$2 == target || $2 == "*" target { print tolower($1); exit }' "$CHECKSUMS"
}

WIN_AMD64_ZIP="token-usage_windows_amd64.zip"
WIN_ARM64_ZIP="token-usage_windows_arm64.zip"
SHA_AMD64=$(lookup_sha "$WIN_AMD64_ZIP")
SHA_ARM64=$(lookup_sha "$WIN_ARM64_ZIP")

if [ -z "$SHA_AMD64" ] || [ -z "$SHA_ARM64" ]; then
    echo "error: missing Windows zip checksums ($WIN_AMD64_ZIP / $WIN_ARM64_ZIP) in $CHECKSUMS" >&2
    exit 1
fi

mkdir -p "$OUT_DIR"

cat > "$OUT_DIR/token-usage.json" <<EOF
{
    "version": "$VER",
    "description": "Multi-provider AI coding quota monitor and safe Codex / Antigravity account manager",
    "homepage": "https://github.com/$REPO",
    "license": "MIT",
    "architecture": {
        "64bit": {
            "url": "$BASE/$WIN_AMD64_ZIP",
            "hash": "$SHA_AMD64"
        },
        "arm64": {
            "url": "$BASE/$WIN_ARM64_ZIP",
            "hash": "$SHA_ARM64"
        }
    },
    "bin": [
        "token-usage.exe",
        ["token-usage.exe", "tu"]
    ],
    "checkver": "github",
    "autoupdate": {
        "architecture": {
            "64bit": {
                "url": "https://github.com/$REPO/releases/download/v\$version/token-usage_windows_amd64.zip"
            },
            "arm64": {
                "url": "https://github.com/$REPO/releases/download/v\$version/token-usage_windows_arm64.zip"
            }
        },
        "hash": {
            "url": "\$baseurl/checksums.txt"
        }
    }
}
EOF

cat > "$OUT_DIR/emmmdty.token-usage.installer.yaml" <<EOF
PackageIdentifier: emmmdty.token-usage
PackageVersion: $VER
InstallerType: zip
NestedInstallerType: portable
NestedInstallerFiles:
  - RelativeFilePath: token-usage.exe
    PortableCommandAlias: token-usage
  - RelativeFilePath: token-usage.exe
    PortableCommandAlias: tu
Installers:
  - Architecture: x64
    InstallerUrl: $BASE/$WIN_AMD64_ZIP
    InstallerSha256: $SHA_AMD64
  - Architecture: arm64
    InstallerUrl: $BASE/$WIN_ARM64_ZIP
    InstallerSha256: $SHA_ARM64
ManifestType: installer
ManifestVersion: 1.9.0
EOF

echo "Generated Scoop and Winget manifests in $OUT_DIR"
