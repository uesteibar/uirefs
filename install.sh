#!/bin/sh
# uirefs installer: download the release binary, verify its sha256, install it
# and hand over to `uirefs init`, which does the rest (settings, service, MCP
# clients, skills, semantic search). Everything after the script name goes to
# `uirefs init`: try `--yes` to accept every default.
#
#   curl -fsSL https://raw.githubusercontent.com/uesteibar/uirefs/main/install.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/uesteibar/uirefs/main/install.sh | sh -s -- --yes
#   ./install.sh --from-source        # in a checkout: build with Go instead
#
# Environment:
#   UIREFS_BIN          directory for the binary       (default ~/.local/bin)
#   UIREFS_VERSION      release tag to install         (default: the latest)
#   UIREFS_RELEASE_URL  base URL of the release files  (default: GitHub)
set -eu

REPO_URL=https://github.com/uesteibar/uirefs
ARCHIVE_PREFIX=uirefs
CHECKSUMS=checksums.txt

say() { printf '%s\n' "$*"; }
die() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

usage() {
	cat <<'USAGE'
usage: install.sh [--from-source] [uirefs init options]

Downloads the uirefs release binary, verifies its sha256, installs it to
${UIREFS_BIN:-~/.local/bin} and runs `uirefs init` with the remaining arguments
(for example --yes). With --from-source, builds the checkout with Go instead.
Environment: UIREFS_BIN, UIREFS_VERSION, UIREFS_RELEASE_URL.
USAGE
}

detect_platform() {
	case $(uname -s) in
	Linux) OS=linux ;;
	Darwin) OS=darwin ;;
	*) die "unsupported system $(uname -s): uirefs has Linux and macOS builds" ;;
	esac
	case $(uname -m) in
	x86_64 | amd64) ARCH=amd64 ;;
	arm64 | aarch64) ARCH=arm64 ;;
	*) die "unsupported architecture $(uname -m): uirefs has amd64 and arm64 builds" ;;
	esac
}

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		die "need sha256sum or shasum to verify the download"
	fi
}

download() {
	curl -fsSL "$1" -o "$2" || die "could not download $1"
}

install_binary() { # src dir
	mkdir -p "$2"
	cp "$1" "$2/uirefs.new"
	chmod 755 "$2/uirefs.new"
	mv -f "$2/uirefs.new" "$2/uirefs"
}

fetch_release() { # tmp -> binary path in $FETCHED
	command -v curl >/dev/null 2>&1 || die "curl is required"
	command -v tar >/dev/null 2>&1 || die "tar is required"
	detect_platform
	archive=${ARCHIVE_PREFIX}_${OS}_${ARCH}.tar.gz
	if [ -n "${UIREFS_RELEASE_URL:-}" ]; then
		base=${UIREFS_RELEASE_URL%/}
	elif [ -n "${UIREFS_VERSION:-}" ]; then
		base=$REPO_URL/releases/download/$UIREFS_VERSION
	else
		base=$REPO_URL/releases/latest/download
	fi
	say "  download  $archive"
	download "$base/$archive" "$1/$archive"
	download "$base/$CHECKSUMS" "$1/$CHECKSUMS"
	want=$(awk -v f="$archive" '$2 == f || $2 == "*" f { print $1 }' "$1/$CHECKSUMS")
	[ -n "$want" ] || die "$CHECKSUMS has no entry for $archive"
	got=$(sha256_of "$1/$archive")
	[ "$want" = "$got" ] || die "checksum mismatch for $archive (expected $want, got $got); nothing was installed"
	say "  verify    sha256 ok"
	mkdir "$1/x"
	tar -xzf "$1/$archive" -C "$1/x"
	[ -f "$1/x/uirefs" ] || die "$archive has no uirefs binary"
	FETCHED=$1/x/uirefs
}

build_source() { # tmp -> binary path in $FETCHED
	root=$(cd "$(dirname "$0")" && pwd)
	[ -f "$root/go.mod" ] && [ -d "$root/cmd/uirefs" ] || die "--from-source needs a uirefs checkout: run ./install.sh from the clone"
	if command -v go >/dev/null 2>&1; then
		gobuild="go"
	elif command -v mise >/dev/null 2>&1; then
		gobuild="mise exec -- go"
	else
		die "Go is not installed: install it (https://go.dev/dl) or use mise, then run again"
	fi
	version=$(git -C "$root" describe --tags --always --dirty 2>/dev/null || echo dev)
	say "  build     $version"
	(cd "$root" && CGO_ENABLED=0 $gobuild build -trimpath -ldflags "-s -w -X main.version=$version" -o "$1/uirefs" ./cmd/uirefs) || die "go build failed"
	FETCHED=$1/uirefs
}

main() {
	from_source=0
	for a in "$@"; do
		case $a in
		-h | --help)
			usage
			exit 0
			;;
		--from-source) from_source=1 ;;
		esac
	done
	# --from-source is ours; everything else is for `uirefs init`.
	for a in "$@"; do
		shift
		[ "$a" = --from-source ] || set -- "$@" "$a"
	done

	bin_dir=${UIREFS_BIN:-$HOME/.local/bin}
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	say "uirefs install"
	if [ "$from_source" -eq 1 ]; then build_source "$tmp"; else fetch_release "$tmp"; fi
	install_binary "$FETCHED" "$bin_dir"
	say "  install   $bin_dir/uirefs"
	say ""

	# With `curl | sh` stdin is the pipe: answer the questions on the terminal.
	if [ ! -t 0 ] && ( : </dev/tty ) 2>/dev/null; then
		exec "$bin_dir/uirefs" init "$@" </dev/tty
	fi
	exec "$bin_dir/uirefs" init "$@"
}

main "$@"
