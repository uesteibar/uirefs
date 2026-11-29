# Deploy

`uirefs init` (started by `install.sh`) installs and starts the user service; there is no template to copy
by hand. It renders the unit or plist from Go (`cmd/uirefs/init_service.go`).

## Unit

On Linux `init` writes `${XDG_CONFIG_HOME:-~/.config}/systemd/user/<UIREFS_UNIT>.service` (default unit name
`uirefs`) with `Restart=on-failure` and `RestartSec=2`, enables it at login, and enables linger for the current
user (`loginctl enable-linger`, no sudo) so it keeps running after logout. The command line is
`uirefs serve`; port and data directory come from `~/.config/uirefs/config.json` (`UIREFS_CONFIG` overrides).
The unit only carries what the host guard and embeddings need: `UIREFS_PUBLIC_URL`, `UIREFS_EMBED_URL`,
`UIREFS_EMBED_MODEL`. A header comment holds the version and a checksum of the binary, so a new binary changes
the unit and restarts the service; the same binary leaves it `unchanged`.

On macOS it writes a `launchd` agent to `~/Library/LaunchAgents/<UIREFS_UNIT>.plist` with the same command
line and `KeepAlive` on a failed exit. That path is untested.

The data directory holds the SQLite file and every asset; it is the only state, so backing uirefs up means
copying it (`~/.local/share/uirefs` by default).

## Check, update, remove

```sh
systemctl --user status uirefs
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:4880/api/references
journalctl --user -u uirefs -f
uirefs init               # change a setting, or re-run: unchanged when nothing differs
./install.sh              # update to the latest release
./uninstall.sh            # service, MCP entries, config
./uninstall.sh --binary --purge-data
```

## Exposing it

There is no auth. Keep it on `127.0.0.1` or a private network: publishing it (a tailnet name, a proxy) is the
owner's step. If agents should use that URL, run `uirefs init --public-url <URL>`: it registers
`<URL>/mcp` in the MCP clients and passes the URL to the service, which then accepts that host name (other
names get a 403). For more names set `UIREFS_ALLOWED_HOSTS` (comma separated) in the unit.

## Optional embeddings

`init` detects Ollama on `127.0.0.1:11434` and offers it (`embed_url` and model in the config), then runs
`uirefs reindex`. To use another endpoint: `uirefs init` with `UIREFS_EMBED_URL=… UIREFS_EMBED_MODEL=…`, or
edit the config and run `uirefs reindex`. With no endpoint nothing about embeddings is loaded, and with the
endpoint down search falls back to keywords. `sidecar/README.md` starts the sidecar.
