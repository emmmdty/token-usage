#!/bin/sh
#
# Local mirror of the CI lint/test/build jobs. Run it before pushing, or let
# .githooks/pre-push call it automatically.
#
# On WSL it also copies the tree to a Windows-local directory and runs the
# Windows test suite through the Windows Go toolchain. macOS runtime tests
# still need the CI matrix; cross-compiling catches build breakage.

set -eu

cd "$(dirname "$0")/.."

fail() {
    echo "FAILED: $*" >&2
    exit 1
}

echo "==> gofmt"
UNFORMATTED=$(gofmt -l .)
if [ -n "$UNFORMATTED" ]; then
    echo "$UNFORMATTED"
    fail "gofmt found unformatted files (run: gofmt -w .)"
fi

echo "==> go vet"
go vet ./...

echo "==> golangci-lint"
if ! command -v golangci-lint >/dev/null 2>&1; then
    fail "golangci-lint not installed; install the pinned version:
  go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0"
fi
golangci-lint run ./...

# Run tests with a clean PATH like GitHub runners. Otherwise tools installed
# only on this machine (for example ~/.local/bin/agy or codex) can hide tests
# that incorrectly depend on host tooling and then fail in CI.
GO_DIR=$(dirname "$(command -v go)")
CLEAN_PATH="$GO_DIR:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

echo "==> go test -race (clean PATH)"
PATH="$CLEAN_PATH" \
    TOKEN_USAGE_MASTER_PASSWORD=ci-test-master-password \
    TOKEN_USAGE_KEYRING_DISABLED=1 \
    TOKEN_USAGE_AGY_BIN= \
    TOKEN_USAGE_CODEX_BIN= \
    go test -race -count=1 ./...

echo "==> coverage"
COVERAGE_FILE=coverage.out
PATH="$CLEAN_PATH" \
    TOKEN_USAGE_MASTER_PASSWORD=ci-test-master-password \
    TOKEN_USAGE_KEYRING_DISABLED=1 \
    TOKEN_USAGE_AGY_BIN= \
    TOKEN_USAGE_CODEX_BIN= \
    go test -count=1 -coverprofile="$COVERAGE_FILE" -covermode=atomic ./...
go tool cover -func="$COVERAGE_FILE" | tail -1
rm -f "$COVERAGE_FILE"

echo "==> cross-compile"
for goos in linux darwin windows; do
    for goarch in amd64 arm64; do
        echo "  ${goos}/${goarch}"
        GOOS=$goos GOARCH=$goarch go build ./...
    done
done

# WSL can run the Windows test suite through the Windows Go toolchain. The
# source is copied to a Windows-local directory because Go's file locking and
# module cache do not work over the \\wsl.localhost 9p share.
run_windows_tests() {
    if [ "${TU_SKIP_WINDOWS:-}" = "1" ]; then
        echo "  skipped (TU_SKIP_WINDOWS=1)"
        return 0
    fi
    if [ -z "${WSL_DISTRO_NAME:-}" ] || ! command -v cmd.exe >/dev/null 2>&1; then
        echo "  skipped (not running under WSL)"
        return 0
    fi
    if ! command -v rsync >/dev/null 2>&1; then
        echo "  skipped (rsync is required to copy the tree to Windows)"
        return 0
    fi
    if ! command -v powershell.exe >/dev/null 2>&1; then
        echo "  skipped (powershell.exe not found)"
        return 0
    fi

    win_temp_win=$(cmd.exe /d /c 'echo %TEMP%' 2>/dev/null | tr -d '\r' | tail -n 1)
    if [ -z "$win_temp_win" ]; then
        echo "  skipped (cannot resolve the Windows %TEMP% directory)"
        return 0
    fi
    win_temp=$(wslpath -u "$win_temp_win" 2>/dev/null || true)
    if [ -z "$win_temp" ]; then
        echo "  skipped (wslpath cannot translate the Windows temp path)"
        return 0
    fi
    if ! cmd.exe /d /c 'go version' >/dev/null 2>&1; then
        echo "  skipped (Windows Go toolchain not found in PATH)"
        return 0
    fi

    key=$(printf '%s' "$PWD" | cksum | awk '{print $1}')
    dest_name="token-usage-ci-$key"
    dest="$win_temp/$dest_name"
    printf '  copying to %s\\%s\n' "$win_temp_win" "$dest_name"
    mkdir -p "$dest"
    rsync -a --delete \
        --exclude=.git \
        --exclude=/token-usage \
        --exclude=/token-usage.exe \
        --exclude=/dist \
        --exclude=.superpowers \
        --exclude=.playwright-cli \
        ./ "$dest"/

    # cmd.exe mangles escaped quotes passed from WSL; PowerShell handles
    # Windows paths with spaces correctly.
    if ! powershell.exe -NoProfile -NonInteractive -Command \
        "Set-Location -LiteralPath \"$win_temp_win\\$dest_name\"; \$env:GOTOOLCHAIN='local'; \$env:GOPROXY='${TU_WINDOWS_GOPROXY:-https://proxy.golang.org,direct}'; \$env:TOKEN_USAGE_KEYRING_DISABLED='1'; \$env:TOKEN_USAGE_MASTER_PASSWORD='ci-test-master-password'; go test -count=1 ./...; exit \$LASTEXITCODE" < /dev/null; then
        fail "Windows test suite failed"
    fi
}

echo "==> Windows tests (WSL)"
run_windows_tests

echo "All local CI checks passed."
