# Changelog

Write user-facing changes under "Unreleased" as you make them. `scripts/release.sh` turns that section into the
next version's notes; when it is empty, it uses the commit subjects since the last tag.

## Unreleased

## v0.1.0 (2026-11-30)

First tagged release: prebuilt binaries and a one-command setup.

**Install**
- One line installs a prebuilt binary (Linux and macOS, amd64 and arm64) after checking its sha256, then runs
  `uirefs init`. Go is no longer needed.
- `uirefs init` sets up the config, the user service (systemd or launchd), the MCP server in the agent CLIs it
  finds (claude, codex, hermes, pi), the skills, and semantic search when Ollama has an embedding model. It ends
  with a real MCP check. Running it again changes nothing.
- `uirefs uninstall` removes the service, the MCP entries and the config; data stays unless `--purge-data`.

**Library**
- New type `screens`: a still design shot, a flow or a mockup of one or more screens. Images are enough; no demo
  is expected.
- Reference ids are never reused. The first start migrates an existing library and keeps every id.
- MCP `patch` replaces `update`: it changes only the fields you send, adds and removes tags and assets one by one,
  and applies nothing when one part fails.
- `add` refuses a source that is already saved (twitter.com, `?s=`, `utm_*` and `www.` variants count as the
  same) and names the references it has; `allow_duplicate: true` saves another piece of the same source.
- Each reference has a `note` for your own words; search finds it.

**Web UI**
- Demo toolbar: viewport (Fit, 390, 1440), pause, speed (0.25×, 0.5×, 1×) and replay.
- Edit title, note, description, behavior and tags in the detail.
- ⌘K (Ctrl+K) searches and opens references from the keyboard.
- `concept:` tags leave the tag rail; Delete is only in the detail.

**Skills**
- New: `uirefs` (where to start), `ui-reference-implementation` (build from a reference and compare it frame by
  frame), `ui-reference-curation` (tidy tags, find missing demos, re-check approximations).

