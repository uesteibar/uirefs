set shell := ["bash", "-cu"]

port := env_var_or_default("PORT", "4880")

# Vet and run all tests
check:
    go vet ./...
    go test ./...

# Static single binary (no cgo)
build:
    CGO_ENABLED=0 go build -ldflags="-s -w" -o uirefs ./cmd/uirefs

# Run on 127.0.0.1 with a throwaway data dir
dev:
    CGO_ENABLED=0 go run ./cmd/uirefs serve --port {{port}} --data ./data

# Create a worktree under worktrees/<name> on a new branch <name>
worktree name:
    git worktree add worktrees/{{name}} -b {{name}}

# Cross-compile the four release archives and checksums.txt into dist/
dist:
    scripts/dist.sh

# Bump the version, write the CHANGELOG section, check, commit and tag (never pushes): just release minor
release level:
    scripts/release.sh {{level}}

# Show what `just release <level>` would do, without changing anything
release-dry level:
    scripts/release.sh {{level}} --dry-run

# Build from this checkout, install the binary and run uirefs init (see install.sh)
install:
    ./install.sh --from-source

# Remove the service, the MCP entries and the config (see uninstall.sh)
uninstall:
    ./uninstall.sh
