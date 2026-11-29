# uirefs

A library of UI references for your coding agents, to fight AI slop.

Left alone, an agent designs the average UI: the same cards, gradients and spacing as everything else.
uirefs gives it something better to start from: the components, sites, animations, identities and
resources **you** collect, each saved with images, a working demo and notes on how it behaves.

![The uirefs web UI](docs/screenshot.png)

## How it works

1. **Save.** Found something good online? Send the link to your agent and tell it to save it in uirefs.
   The agent reads the page, captures images, takes the interactive demo when it can, and writes down what
   it is and how it behaves.
2. **Browse.** You get a web UI to search, filter and clean up the library.
3. **Use.** When an agent designs or builds UI, it searches the library over MCP, picks the references that
   fit, and fetches everything it needs to implement them and check the result.

It is one static Go binary with a web UI and an MCP server, self-hosted, with no authentication (the network
is the access control). Design, data model, MCP tools and the acceptance list:
[`docs/design.md`](docs/design.md).

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/uesteibar/uirefs/main/install.sh | sh
```

It downloads the release binary for your system (Linux or macOS, amd64 or arm64), checks its sha256,
installs it to `${UIREFS_BIN:-~/.local/bin}/uirefs` and runs `uirefs init`, which asks a few questions
(each with a default in brackets) and does the rest in about a minute. Run `uirefs init` again to change a
setting: a second run changes nothing else.

- **Settings** (data directory, port, public URL) go to `~/.config/uirefs/config.json`, which `uirefs serve`
  reads. Flags win over environment variables, which win over the config file.
- **Service:** a user service (`systemd --user` on Linux, a `launchd` agent on macOS) on
  `127.0.0.1:4880`; it waits for `GET /api/references` and runs `uirefs doctor`.
- **MCP clients:** registers the server in the ones it finds on `PATH` (`claude`, `codex`, `hermes`, `pi`),
  each behind a yes/no question.
- **Skills:** offers the skills in [`skills/`](skills) through `npx`, when it is installed.
- **Semantic search:** if Ollama runs on `127.0.0.1:11434` with an embedding model, offers it and embeds the library.
  Otherwise search is by keywords.
- **Smoke test:** a real MCP call (`initialize`, `tools/list`, `guide`), then a final screen with the web UI,
  the MCP URL and the page to capture from your phone and browser (`<web>/#/setup`).

Without a terminal and without `--yes`, `init` registers no MCP client and installs no skill.

Other ways: `go install github.com/uesteibar/uirefs/cmd/uirefs@latest && uirefs init`, or in a checkout
`./install.sh --from-source` (builds with Go; needs the version in `go.mod`).

**If you are a coding agent:** run `curl -fsSL https://raw.githubusercontent.com/uesteibar/uirefs/main/install.sh | sh -s -- --yes`,
then call the MCP `guide` tool before saving or searching references.

### Prompt for your agent

Paste this into a coding agent to install uirefs and connect it:

```text
Install uirefs (https://github.com/uesteibar/uirefs) on this machine and connect it to yourself.

1. Run: curl -fsSL https://raw.githubusercontent.com/uesteibar/uirefs/main/install.sh | sh -s -- --yes
   It installs a prebuilt binary (no sudo), starts a user service on 127.0.0.1:4880, registers the MCP
   in the clients it finds on PATH (claude, codex, hermes, pi) and installs the skills when npx exists.
2. If your own client is not registered, add the MCP by hand: streamable HTTP,
   http://127.0.0.1:4880/mcp, no auth.
3. Verify with real calls: curl http://127.0.0.1:4880/api/references, then call the MCP
   `guide` and `search` tools. Read `guide` before saving anything.
4. Do not expose the service beyond localhost: it has no authentication.
   Report what you installed, the commands that ran and any step that failed.
```

`uirefs init` flags: `--yes`, `--dry-run`, `--json`, `--port N`, `--data DIR`, `--public-url URL`,
`--no-service`, `--no-mcp`, `--no-skills`, `--mcp claude,codex,hermes,pi`, `--force`. Environment:
`UIREFS_BIN` and `UIREFS_VERSION` (for `install.sh`), `UIREFS_CONFIG`, `UIREFS_DATA`, `UIREFS_PORT`,
`UIREFS_UNIT`, `UIREFS_PUBLIC_URL` (the URL agents should use, for example a private HTTPS name; the MCP URL is
`<UIREFS_PUBLIC_URL>/mcp`), `UIREFS_EMBED_URL`, `UIREFS_EMBED_MODEL`, `HERMES_PROFILE`.

`./uninstall.sh` (or `uirefs uninstall`) removes the service, the MCP entries and the config. The binary and the
data stay unless you pass `--binary` and `--purge-data`.

There is no authentication: keep the service on localhost or a private network. Exposing it (a
tailnet name, a proxy) is your step, and anyone who reaches it can read and delete references.

The service answers only to `localhost`, IP addresses and the host in `UIREFS_PUBLIC_URL` (more names:
`UIREFS_ALLOWED_HOSTS`, comma separated); any other `Host` gets a 403, which stops DNS rebinding from a web
page. `POST /mcp` refuses cross-origin and non-JSON requests. An MCP caller can make `add` read a local file
or fetch a URL as an asset: that is a feature for your agents, so only connect agents you trust.

## Update

The service and the skills are updated separately.

**The service.** Run the install line again. It installs the latest release, restarts the service when the binary
changed and keeps your data. `UIREFS_VERSION=v2.0.0` picks a release. From a checkout: `git pull && ./install.sh --from-source`.

**The skills.** If you installed them with `npx skills add`, update them with:

```sh
npx -y skills update -g -y
```

`npx -y skills list` shows what is installed. If an update does not bring a skill up to date, run `uirefs init`
again to install them over the old copy. If your agent reads the skills straight from your checkout (a link to
`skills/`), `git pull` is enough.

## Build

```sh
just build          # CGO_ENABLED=0 go build -o uirefs ./cmd/uirefs
just check          # go vet ./... && go test ./...
```

Go comes from `mise.toml`; run `mise install` in a fresh checkout if `go` is missing.

## Run

```sh
./uirefs serve --port 4880 --data ./data
```

- Web UI: `http://127.0.0.1:4880/`
- MCP: `http://127.0.0.1:4880/mcp` (streamable HTTP, no auth)

`--data` holds the SQLite file and every asset, and is the only state; default `./data`.
Other commands: `uirefs reindex --data DIR`, `uirefs doctor --data DIR` and `uirefs version`.

## Search

Keyword search (SQLite FTS5) is always on. Semantic search is optional: point `UIREFS_EMBED_URL` at an
OpenAI-compatible `/v1/embeddings` endpoint, then run `uirefs reindex` once — and again after changing
the endpoint or model. With the variable unset, nothing about embeddings is loaded, and with the
endpoint down search still answers from keywords.

```sh
UIREFS_EMBED_URL=http://127.0.0.1:48900/v1/embeddings ./uirefs serve --port 4880 --data ./data
UIREFS_EMBED_URL=http://127.0.0.1:48900/v1/embeddings ./uirefs reindex --data ./data
```

`sidecar/` is a small local implementation of that endpoint (Xenova/all-MiniLM-L6-v2, int8), and
`deploy/` has the unit template the installer renders. `tools/mock/` is a mock of the JSON API for
working on the web UI without a service.

## License

MIT, see [`LICENSE`](LICENSE). The UI uses the [Allo](https://allo.joshpuckett.me/) typeface by Josh Puckett
(SIL Open Font License 1.1, see [`web/fonts/OFL.txt`](web/fonts/OFL.txt) and
[`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md)).
