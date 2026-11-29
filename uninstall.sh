#!/bin/sh
# uirefs uninstaller: runs `uirefs uninstall` from the installed binary. It
# removes the user service, the MCP entries and the config; the binary and the
# data stay unless you pass --binary / --purge-data.
#
#   ./uninstall.sh [--binary] [--purge-data] [--yes] [--dry-run]
#
# Environment: UIREFS_BIN (directory of the binary, default ~/.local/bin)
set -eu

bin=${UIREFS_BIN:-$HOME/.local/bin}/uirefs
if [ ! -x "$bin" ]; then
	bin=$(command -v uirefs 2>/dev/null || true)
fi
if [ -z "$bin" ] || [ ! -x "$bin" ]; then
	printf 'error: uirefs is not installed (no binary in %s or on PATH)\n' "${UIREFS_BIN:-$HOME/.local/bin}" >&2
	exit 1
fi
exec "$bin" uninstall "$@"
