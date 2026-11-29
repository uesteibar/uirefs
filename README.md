# uirefs

A library of UI references for your coding agents, to fight AI slop.

Left alone, an agent designs the average UI: the same cards, gradients and spacing as everything else.
uirefs gives it something better to start from: the components, sites, animations, identities and
resources **you** collect, each saved with images, a working demo and notes on how it behaves.

![The uirefs web UI](docs/screenshot.png)

## How it works

1. **Capture.** Found something good? Send the link to your agent ("save https://… to uirefs"), or drop it in
   the **inbox** from wherever you are: the share sheet on your phone, a bookmarklet in your browser, or ⌘K in
   the web UI. Add a line on what you like about it.
2. **Save.** An agent turns each link into a reference: it reads the page, captures images, takes the
   interactive demo when it can (or recreates it), and writes down what it is and how it behaves. Inbox links
   are processed when you say "process my uirefs inbox", or on a schedule. When the agent needs a decision
   ("the page or its components?"), it asks you in the inbox instead of guessing.
3. **Browse.** The web UI searches and filters the library, plays demos at 390 or 1440 wide and at 0.25× speed,
   shows a demo next to its source clip, and lets you edit titles, tags and your own notes.
4. **Use.** When an agent designs or builds UI, it searches the library over MCP, picks the references that
   fit, and fetches everything it needs to implement them and check the result frame by frame.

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

## Capture from anywhere

Open `<your uirefs URL>/#/setup` in the web UI: it has every step below with your own address filled in and a
Copy button on each snippet.

- **Any agent chat:** "save https://… to uirefs" (now), or "add https://… to the uirefs inbox" (later).
- **Desktop browser:** drag the "Save to uirefs" bookmarklet to your bookmarks bar. On any page, click it, add
  a note, press Save.
- **Web UI:** ⌘K (Ctrl+K), paste a URL, Enter.
- **Android:** open uirefs in Chrome, Menu → Install app. Then Share → uirefs from any app.
- **iPhone:** a two-step Shortcut ("Receive URLs from Share Sheet" → "Open URL `<uirefs>/share?url=…`"); the
  setup page lists each tap. Then Share → Save to uirefs.

A phone must reach the service, so it needs an address other than `127.0.0.1`: a private network name such as a
tailnet, set with `uirefs init --public-url https://<name>`. Android only offers "Install app" over HTTPS.

**Processing the inbox.** Ask any agent with the uirefs MCP: "process my uirefs inbox". It claims links one by
one, saves each, and marks it done, failed (with the reason) or "needs your answer". Answer in the inbox view
(the top bar shows a dot when something waits for you) and the link goes back to the queue. To process it on a
schedule, run a headless agent from cron with the same prompt and permission to use the uirefs tools, for
example `claude -p "Process my uirefs inbox" --allowedTools "mcp__uirefs,WebFetch"`. A scheduled run can only
do what that agent may do without asking: recreating a demo needs a browser and a shell, so those links may
come back as "needs your answer".

## Skills

The skills in [`skills/`](skills) teach an agent how to work with the library. `uirefs init` offers to install
them; by hand (drop the `--skill` flags you do not want):

```sh
npx -y skills add uesteibar/uirefs -g -y --skill uirefs --skill ui-reference-ingestion \
  --skill ui-reference-recreation --skill ui-reference-search --skill ui-reference-implementation \
  --skill ui-reference-curation
```

| Skill | What it does |
|---|---|
| `uirefs` | Entry point: which tool or skill does each job |
| `ui-reference-ingestion` | Save a link with images and a working demo; process the inbox |
| `ui-reference-recreation` | Rebuild a gated or video-only piece from its public preview |
| `ui-reference-search` | Look for inspiration before designing (optional, 1 to 3 queries) |
| `ui-reference-implementation` | Build from a reference and compare it frame by frame |
| `ui-reference-curation` | Audit tags, missing demos and approximations; fix what you approve |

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

`uirefs init` finds Ollama with an embedding model (`ollama pull nomic-embed-text`) and sets this up for you.
`sidecar/` is a small local implementation of that endpoint (Xenova/all-MiniLM-L6-v2, int8) for a checkout.
[`deploy/README.md`](deploy/README.md) describes the service `init` installs. `tools/mock/` is a mock of the
JSON API for working on the web UI without a service.

## License

MIT, see [`LICENSE`](LICENSE). The UI uses the [Allo](https://allo.joshpuckett.me/) typeface by Josh Puckett
(SIL Open Font License 1.1, see [`web/fonts/OFL.txt`](web/fonts/OFL.txt) and
[`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md)).
