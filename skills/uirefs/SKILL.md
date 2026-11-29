---
name: uirefs
description: "Use when the user mentions uirefs or their UI reference library."
version: 1.0.0
author: uesteibar
license: MIT
---

# uirefs: the user's library of UI references

## When to Use

Load it when the user names uirefs, "my UI library", "my references", or asks to save, find, use or tidy UI
references. It says which tool or skill does each job. It is short on purpose: the library's own `guide` tool
holds the rules for saving.

## What it is

A self-hosted library of components, sites, animations, identities and resources that the user collected. Each
reference has images, usually a working HTML demo, sometimes a clip, a `description` (what and why), `behavior`
(observable facts an implementer can check) and the user's own `note`. Agents reach it through the MCP server
`uirefs`:

| Tool | Use |
|---|---|
| `search`, `get`, `list_tags` | Find references and read everything about one |
| `add`, `patch`, `delete` | Save, change (only the fields you send; tags with `add_tags`/`remove_tags`), remove |
| `inbox_add`, `inbox_list`, `inbox_claim`, `inbox_resolve` | The queue of links the user captured to save later |
| `guide` | The rules for saving: types, tags, demos. Call it before your first `add` |

The web UI (same host as the MCP, path `/`) is where the user browses, edits and answers inbox questions.

## Which job, which skill

| The user says | Do |
|---|---|
| "Save this link / tweet / site to uirefs" | `ui-reference-ingestion` if installed; otherwise `guide`, then `add` |
| "Add it to the inbox", "for later" | `inbox_add(url, note)`; do not process it now |
| "Process my uirefs inbox" | `ui-reference-ingestion`, section "Process the inbox" |
| You design or build UI and the direction is open | `ui-reference-search` (optional, 1 to 3 queries) |
| "Implement r_12", "build it like that reference" | `ui-reference-implementation` |
| The code of a piece is gated or only a video exists | `ui-reference-recreation` |
| "Clean up / tidy the library", "fix the tags", "which refs have no demo" | `ui-reference-curation` |

If a skill in the table is not installed, use the MCP tools directly and the `guide`.

## Not connected?

If no `uirefs` MCP server answers, say so in one line and continue without it, unless the user asked about
uirefs itself. To set it up, the user runs `curl -fsSL https://raw.githubusercontent.com/uesteibar/uirefs/main/install.sh | sh`
(or `uirefs init` when the binary is already there). It installs the service, connects the agents it finds and
prints the web URL. Do not install it without the user's go.

## Rules

- References are inspiration and specifications, not code to paste. Fit them to the project's own design system.
- Say which references you used (id and title) and what you took from each.
- Never delete a reference or dismiss an inbox item unless the user asked.
