---
name: ui-reference-curation
description: "Use when tidying a UI reference library: tags, demos, re-checks."
version: 1.1.0
author: uesteibar
license: MIT
---

# Curate the uirefs library

## When to Use

Load it when the user asks to clean up, tidy or review the library, to fix tags, to find references without a
demo, or to re-check demos that feel wrong. A library that only grows gets noisy: near-duplicate tags, one-off
tags, references without demos, approximations nobody re-checked. Curation keeps search useful for agents.

Never delete, merge or rewrite on your own. Every pass is: **audit, propose, apply what the user approves.**

## 1. Audit (read only)

Use the MCP tools (`list_tags`, `search`, `get`) or the JSON API of the same host (`GET /api/references?limit=200`,
`GET /api/references/<id>`, `GET /api/tags`). Build a short report with counts and ids:

- **Tags.** Near-duplicates (`illustration` / `illustrations`, `nav` / `navigation`), tags used once that are not
  `concept:` tags, tags outside the `guide` vocabulary. `concept:` tags are one per reference by design: leave them.
- **Missing demos.** Components and animations whose assets have no `demo`. `screens` references are never missing a demo: images are enough and this is not a gap. Split them: has a clip (a recreation is
  possible), has only images, was saved without a demo on purpose (the description says so: leave those).
- **Approximations.** References tagged `recreated` whose `behavior` says timings are not measured, or lists
  things it could not see. These are the candidates for a re-check.
- **Duplicates.** References with the same source URL or nearly the same title and images.
- **Thin text.** An empty `behavior`, or a `description` that does not say why it is good. Search depends on them.

## 2. Propose

Give the user the report in one message: each finding, the ids, the change you propose, and the cost (a tag rename
is cheap; a recreation is about 40 minutes each). Group the cheap fixes so the user can approve them in one go.
Ask which of the expensive ones to do.

## 3. Apply what was approved

- **Tags:** `patch(id, add_tags: [...], remove_tags: [...])`, one reference at a time. Never send a whole tag list.
- **Text:** `patch` with the new `behavior` or `description`. Read the current value first and keep what is true;
  write observable facts only, and say what was not measured.
- **Missing demo:** follow `ui-reference-ingestion` (or `ui-reference-recreation` for gated code), then
  `patch(id, add_assets: [...])`.
- **Re-check a recreation:** compare the demo with the clip frame by frame (`ui-reference-ingestion`,
  `references/animation-verification.md`, if installed). Fix the demo, replace it (`add_assets` with the new one,
  `remove_assets` with the old id), and update `behavior` with what you compared.
- **Duplicates:** show both to the user; keep the one they choose; move any extra assets with `add_assets` before
  the user deletes the other.
- **Delete:** only the ids the user named, one `delete` each. Deletion is permanent.

## 4. Close

Report what changed (ids and one line each), what was left and why, and one `search` with a natural sentence that
now finds a reference it missed before, if a text fix was meant to help search.

## Pitfalls

- A tag rename touches every reference that has it: list the ids first and patch each one.
- Some references have no demo on purpose (the user asked, or a library to install). The description says it.
- Do not rewrite the user's `note`; it is theirs.
