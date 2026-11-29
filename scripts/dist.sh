#!/bin/sh
# Cross-compile uirefs for the four release targets into dist/, with a
# checksums.txt. The version comes from `git describe --tags --always --dirty`,
# or from $VERSION when set (a source tree without .git).
#
#   scripts/dist.sh
set -eu

cd "$(dirname "$0")/.."

VERSION=${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}
TARGETS="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"

rm -rf dist
mkdir -p dist
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

for target in $TARGETS; do
	os=${target%/*}
	arch=${target#*/}
	echo "build $os/$arch ($VERSION)"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch \
		go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$stage/uirefs" ./cmd/uirefs
	tar -C "$stage" -czf "dist/uirefs_${os}_${arch}.tar.gz" uirefs
	rm -f "$stage/uirefs"
done

(
	cd dist
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum uirefs_*.tar.gz >checksums.txt
	else
		shasum -a 256 uirefs_*.tar.gz >checksums.txt
	fi
)
echo "dist/ ready: $VERSION"
