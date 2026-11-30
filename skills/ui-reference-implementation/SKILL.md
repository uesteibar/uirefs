---
name: ui-reference-implementation
description: "Use when building UI from a saved reference and verifying it."
version: 1.1.0
author: uesteibar
license: MIT
---

# Implement a UI reference and prove it matches

## When to Use

Load it when the user picks a reference to build: "implement r_12", "make our toggle feel like that one", a link
to `/r/<id>`, or a reference you found with `search` and the user approved. The result is the piece built in the
project's own stack and design system, plus evidence of which `behavior` facts match.

Not for inspiration (that is a search and a line in your notes) and not for saving references (ingestion).

## Procedure

1. **Read the reference.** `get(id)` returns the images, `description`, `behavior`, the user's `note`, the
   `demo_url` with the demo's HTML source, and the `clip_url`. The `note` is what the user wants from it: it
   decides what to keep when the reference and the project disagree. If the reference is tagged `recreated`, its
   demo is an approximation written from a clip: trust the clip over the demo where they differ. A `screens`
   reference has no demo by design: its images are the whole reference, so take the composition and the layout
   from them.
2. **Turn `behavior` into a checklist.** One line per observable fact: layout and sizes, states, what each input
   does, timings and easings, what moves with what. Mark each as `measured` (the behavior gives numbers) or
   `approximate` (words like "about", or "not measured").
3. **Study the demo running.** Open `demo_url` in a browser at the viewport of the stored images (1440 or 390
   wide). Drive it with real input. For motion, play it slowly: in the uirefs web UI the demo toolbar has 0.25×
   and 0.5×; outside it, record it (step 6) and read the frames. Read the demo's source for exact values
   (durations, curves, spring constants, colours) when they are there.
4. **Decide what you take.** Structure, motion, states and feel come from the reference. Colours, type, spacing,
   radii and copy come from the project's design system unless the user says otherwise. Do not paste the demo's
   markup or CSS into the product; rewrite it in the project's idiom. Write the decisions in 2 to 5 lines before
   coding ("motion from r_12: 280 ms spring, overshoot about 6 %; colours: ours").
5. **Build it** in the project, with the project's checks (types, tests, lint).
6. **Compare side by side.** Same viewport, same input, same moments:
   - Static: screenshot the reference demo and your build at rest and after each interaction, at 1440 and 390.
   - Motion: run `templates/compare-pages.mjs` (see its header) with the reference demo URL and your build's URL
     and one actions file. It writes a strip: reference above, build below, same moments left to right. Read it
     tile by tile: when the move starts and ends, its shape (ease, overshoot), place and size at each moment, what
     moves together. Fix and run again until the rows agree or the difference is a decision you wrote down.
   - Only a clip, no demo: compare your build with frames of the clip
     (`ffmpeg -ss <start> -t <dur> -i clip.mp4 -vf fps=30 f/%03d.png`) at the same moments.
7. **Report** to the user: the reference (id, title), what you took and what you changed on purpose, the
   checklist with each item `matches` / `differs (why)` / `not checked`, and the strip or screenshots. A claim
   without a strip or a screenshot is not a check.
8. **Close the loop.** If you learned a fact the reference lacks (a measured duration, a state the clip never
   showed), offer to add it to the reference's `behavior` with `patch`. Do not change it without the user's yes.

## Pitfalls

- **A hidden tab pauses animations.** Keep the browser tab in front, or the demo looks frozen.
- **Timings in `behavior` written "about"** come from low-frequency frames. Do not tune your build to beat them;
  match the shape and the order of the motion.
- **The demo runs in a sandbox** (no storage, no `parent`). A demo that "does not save" is not a bug to copy.
- **Same input on both sides.** A comparison with a different pointer path or start moment proves nothing; use one
  actions file for both.
- **Respect `prefers-reduced-motion`** in the build even when the reference does not.
