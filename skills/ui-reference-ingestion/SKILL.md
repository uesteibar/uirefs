---
name: ui-reference-ingestion
description: "Use when saving UI references with a demo into a library."
version: 1.3.0
author: uesteibar
license: MIT
---

# Ingest UI references with an interactive demo

## When to Use

Load it when you are given links, tweets or sites to save as references, when asked to add a demo to saved ones, or to process the uirefs inbox (links the user captured from the phone or the browser to save later). It adds a component, site, animation or identity to the uirefs library (MCP) so it can later be searched, opened and implemented. The library's `guide` tool has the five types and the tag vocabulary: call it before the first `add`. This skill is the procedure to get the material.

## Rules

- **Already saved?** `add` refuses a source URL that is already in the library and lists the references it has. Add images or a demo to one of them with `patch`; call `add` again with `allow_duplicate: true` only for a different piece of the same source (another component of the same library page).
- **Ask when it is unclear what to save.** A link to a site that also has a component library (or templates) can mean the page or the components. If you cannot tell, ask before ingesting: "the site as a reference, or its components?" Do not guess and do not save both. Once the user says "the components", save components only, not the page.
- **An interactive demo is the point.** Get the real one if the source serves it; otherwise recreate it. A static image or a clip is the last fallback, and the description then says why.
- **Do not break access control:** no forged logins, no API calls the page does not make, no paid downloads. Gated code is recreated from the public preview and tagged `recreated`.
- **Collections have no cap.** Save what the user asks for. If they say "the components" of a big library and not which, ask whether they want all of them, a selection or a number. Classify by what you would copy.
- Write `behavior` from frames and DOM you actually looked at. Say what you could not see instead of guessing.
- **Reproduce motion from numbers.** Before you build a demo that moves, write a motion table (what moves, when, in which order, with what curve) from measurements of the clip's frames, not from a description: `references/animation-reproduction.md`.
- **A demo that moves is compared with its source frame by frame.** A screenshot at rest and a clean console do not show that the motion is right. Follow `references/animation-verification.md`, attach the comparison strip, and say in `behavior` which transitions you compared and which you did not.

## Procedure per source

1. **Open it and find the pieces.** Page: browser at 1440 wide for desktop images; if the shared browser will not resize, use headless `chromium --headless=new --window-size=1440,900 --hide-scrollbars --virtual-time-budget=12000 --screenshot=...` (add `--use-gl=swiftshader --enable-unsafe-swiftshader` for WebGL). X post: fetch it through a public mirror (see the usage guide).
2. **Find the code, in this order** (commands in `references/demo-extraction.md`):
   1. a registry file (`/r/<name>.json` with the files inline);
   2. a "copy code" button: its URL is in the site's JS chunks;
   3. the public repo of an open-source library;
   4. the page saved as one HTML file;
   5. nothing usable: recreate.
3. **Make one self-contained HTML file.** React/TS goes through `templates/bundle-component.mjs` (Tailwind or shadcn code: `templates/bundle-tailwind-component.mjs`, see `references/demo-extraction.md`); plain HTML is used as is. The demo runs in a sandboxed iframe with an opaque origin: no cookies, `localStorage` or access to `parent`; scripts, styles, fonts and images from https are fine.
4. **Recreate when the code is gated** (paid component, WebGL scene, video-only). If the `ui-reference-recreation` skill is installed, it has the full procedure (preview, reference pack, spec, review). Without it: write down the measurable facts first (layout, colours, text, sizes, timings, every interaction), build one HTML file from them (for anything that moves, `references/animation-reproduction.md`: a motion table with measured numbers before the code), then verify it (next step). If a recreation does not converge, say so in the description and save without a demo.
5. **Verify.** A demo with motion (animation, transition, gesture, scroll effect): compare it with the source frame by frame, `references/animation-verification.md`; `templates/frame-compare.mjs` makes the comparison strip. A static piece: look at it at rest and after each interaction, at 1440 and 390 wide.
6. **A clip of a live component:** when the source has no video, see the CDP frame-loop recipe in `references/demo-extraction.md`.
7. **Save.** New reference: one `add` with images (the comparison strip among them), demo and clip. Existing reference: `patch` with `add_assets` (and `remove_assets` to replace an old demo). If the user said why they want it, put their words in `note`; do not invent a note.
8. **Look at it once in the app** (`#/r/<id>`, tab in front) and run one `search` with a natural sentence to see that it is found.

**Resources.** For a `resource` (library, icon set, font, texture pack, template kit), capture where to get it (package name or download URL), the licence, the formats and the counts in `description`/`behavior`. Build the demo as a gallery or specimen using the library's own assets or package when the licence allows; otherwise save images only.

## Process the inbox

When the user asks to process their uirefs inbox (or a scheduled job does):

1. `inbox_claim()` gives the oldest pending item with the user's `note`, any earlier `question` and `answer`, and
   `existing_refs` when the link is already saved. One item at a time.
2. Already saved (`existing_refs` not empty) and the note asks for nothing new: `inbox_resolve(id, "done",
   message: "already saved as r_12")`. If the note asks for something new (a demo, another component), do that with
   `patch` and resolve `done` with the ref ids.
3. Otherwise ingest it with the procedure above. The user's `note` says what they want from it: it decides "page or
   components" and goes into the reference's `note`.
4. You need the user to decide (page or components, which components, how many)? Do not guess and do not block:
   `inbox_resolve(id, "needs_input", question: "<one short question with the options>")`, then take the next item.
   The user answers in the web UI; the item comes back as pending with the `answer`.
5. Done: `inbox_resolve(id, "done", ref_ids: [...])`. Cannot be saved (dead link, login wall, the recreation did
   not converge): `inbox_resolve(id, "failed", message: "<why, in one line>")`.
6. At the end, tell the user in a few lines: what was saved (ids), what waits for an answer, what failed.

For a scheduled run, a headless agent with the uirefs MCP and this skill gets one prompt: "Process my uirefs
inbox: claim items one by one, save each as the ingestion skill says, ask through needs_input instead of
guessing, and stop when the inbox is empty."

## Pitfalls

- **A demo that looks right at rest can move wrong.** Timing, easing, overshoot and what moves with what only show over time: compare frames (step 5).
- **A hidden tab pauses animations.** Components that wait for `document.hidden` or IntersectionObserver stay invisible in an unfocused tab. Bring the tab to front (`Page.bringToFront`) and wait a few seconds before judging.
- **No clipboard read** for "copy code": find the URL in the JS chunks and fetch it.
- **`npm install` can fail on native postinstall scripts** (for example `sharp`): use `--ignore-scripts`.
- **A page saved as one file** keeps analytics and preload scripts: drop them, inline the stylesheet and fonts, keep images as https URLs.
- **`patch` changes only what you send.** Tags go through `add_tags` and `remove_tags`; `description` and `behavior` are replaced whole, so read the reference first and send the old text plus your addition.
- A network that fails TLS verification (a self-signed certificate on a CDN host) is a blocker: report it, do not switch verification off.
