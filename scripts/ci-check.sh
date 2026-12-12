#!/bin/sh
#
# Local mirror of the CI lint/test/build jobs. Run it before pushing, or let
# .githooks/pre-push call it automatically.
#
# It intentionally excludes the Windows/macOS runtime test matrix: those need
# real runners. Cross-compiling catches platform build breakage, and the test
# suite avoids clock/path assumptions that differ on Windows.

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

echo "==> go test -race"
TOKEN_USAGE_MASTER_PASSWORD=ci-test-master-password \
    TOKEN_USAGE_KEYRING_DISABLED=1 \
    go test -race -count=1 ./...

echo "==> cross-compile"
for goos in linux darwin windows; do
    for goarch in amd64 arm64; do
        echo "  ${goos}/${goarch}"
        GOOS=$goos GOARCH=$goarch go build ./...
    done
done

echo "All local CI checks passed."
