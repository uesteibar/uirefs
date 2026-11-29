#!/usr/bin/env node
// Side-by-side, frame-by-frame comparison of two pages: a reference demo and your build.
//
//   node compare-pages.mjs --ref <url> --build <url> --actions actions.json --out cmp \
//        [--viewport 900x700] [--dur 2] [--frames 8 | --at 0,0.1,0.25,0.5] [--tile 320x320] \
//        [--ref-crop X:Y:W:H] [--build-crop X:Y:W:H] [--settle 1200] [--webgl] [--autoplay]
//
// What it does
//   1. Opens each URL in turn at the same viewport, waits `--settle` ms, then replays `actions.json` with real
//      input while recording the page (CDP screencast, with the browser's own frame timestamps).
//      `--autoplay`: for pages that move by themselves on load; recording starts before the page loads and
//      the timeline starts at load. Use `[]` as the actions file.
//   2. For each moment, takes the last frame each page had shown by then.
//   3. Writes <out>/strip.png (reference on the top row, build on the bottom row, same moments left to right)
//      and <out>/report.json (moments, frame age per tile, page errors).
//
// URLs can be http(s) or file://. A uirefs demo URL works as is (`<host>/demo/<asset id>`).
//
// actions.json: a list of steps, `t` in ms from the first action.
//   {"t":0,   "type":"move",  "x":120, "y":300}
//   {"t":200, "type":"move",  "x":400, "y":300, "ms":600}   // glides there over 600 ms
//   {"t":900, "type":"down"} {"t":950, "type":"up"} {"t":1000, "type":"click", "x":50, "y":60}
//   {"t":1200,"type":"wheel", "dx":0, "dy":240}  {"t":1500,"type":"key", "key":"ArrowRight"}
//
// Needs: node 18+, ffmpeg on PATH, and `npm install playwright` next to this file (CHROME=/path/to/chromium uses
// an installed browser). Time resolution is the browser's frame rate: this checks the shape and timing of
// motion within a frame or two, not exact spring constants.

import { chromium } from "playwright";
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

const argv = process.argv.slice(2);
const opt = {};
for (let i = 0; i < argv.length; i++) {
  if (!argv[i].startsWith("--")) continue;
  const k = argv[i].slice(2), next = argv[i + 1];
  if (next === undefined || next.startsWith("--")) opt[k] = true; else { opt[k] = next; i++; }
}
const need = ["ref", "build", "actions", "out"].filter(k => !opt[k]);
if (need.length) { console.error("missing: " + need.map(k => "--" + k).join(", ")); process.exit(2); }

const dur = +(opt.dur || 2), settle = +(opt.settle || 1200);
const [vw, vh] = (opt.viewport || "900x700").split("x").map(Number);
const [tw, th] = (opt.tile || "320x320").split("x").map(Number);
const out = path.resolve(opt.out);
const actions = JSON.parse(fs.readFileSync(opt.actions, "utf8"));
const run = (cmd, a) => { const r = spawnSync(cmd, a, { encoding: "utf8" }); if (r.status !== 0) { console.error(cmd, a.join(" "), "\n", r.stderr); process.exit(1); } };
const sleep = ms => new Promise(r => setTimeout(r, Math.max(0, ms)));

let moments;
if (opt.at) moments = String(opt.at).split(",").map(Number);
else { const K = Math.max(2, +(opt.frames || 8)); moments = Array.from({ length: K }, (_, i) => (i * dur) / (K - 1)); }

const args = ["--no-sandbox"];
if (opt.webgl) args.push("--use-gl=angle", "--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--ignore-gpu-blocklist");
const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined, args });
const errors = { ref: [], build: [] };

async function record(side, url) {
  const dir = path.join(out, side);
  fs.rmSync(dir, { recursive: true, force: true }); fs.mkdirSync(path.join(dir, "raw"), { recursive: true });
  const page = await browser.newPage({ viewport: { width: vw, height: vh } });
  page.on("pageerror", e => errors[side].push(e.message));
  page.on("console", m => { if (m.type() === "error") errors[side].push(m.text().slice(0, 200)); });
  if (!opt.autoplay) { await page.goto(url, { waitUntil: "load" }); await page.waitForTimeout(settle); }
  const cdp = await page.context().newCDPSession(page);
  const frames = []; let seq = 0;
  cdp.on("Page.screencastFrame", ev => {
    const i = seq++;
    fs.writeFileSync(path.join(dir, "raw", String(i).padStart(4, "0") + ".png"), Buffer.from(ev.data, "base64"));
    frames.push({ i, ms: ev.metadata.timestamp * 1000 });
    cdp.send("Page.screencastFrameAck", { sessionId: ev.sessionId }).catch(() => {});
  });
  await cdp.send("Page.startScreencast", { format: "png", everyNthFrame: 1 });
  await page.waitForTimeout(250);
  if (opt.autoplay) await page.goto(url, { waitUntil: "load" });
  const T0 = Date.now();
  let pos = { x: vw / 2, y: vh / 2 };
  for (const a of actions) {
    await sleep(T0 + a.t - Date.now());
    if (a.type === "move") {
      const from = pos, ms = a.ms || 0, steps = Math.max(1, Math.round(ms / 16));
      for (let s = 1; s <= steps; s++) { await page.mouse.move(from.x + (a.x - from.x) * s / steps, from.y + (a.y - from.y) * s / steps); if (ms) await sleep(ms / steps); }
      pos = { x: a.x, y: a.y };
    } else if (a.type === "down") await page.mouse.down();
    else if (a.type === "up") await page.mouse.up();
    else if (a.type === "click") { await page.mouse.click(a.x, a.y); pos = { x: a.x, y: a.y }; }
    else if (a.type === "wheel") await page.mouse.wheel(a.dx || 0, a.dy || 0);
    else if (a.type === "key") await page.keyboard.press(a.key);
    else console.error("unknown action type: " + a.type);
  }
  await sleep(T0 + dur * 1000 + 300 - Date.now());
  await cdp.send("Page.stopScreencast");
  await page.close();
  if (!frames.length) { console.error(side + ": no frames recorded"); process.exit(1); }
  // Screencast frames carry wall-clock seconds; T0 is wall-clock ms too.
  const tiles = [];
  const crop = opt[side + "-crop"];
  const vf = [crop ? (([x, y, w, h]) => `crop=${w}:${h}:${x}:${y}`)(crop.split(":")) : null,
    `scale=${tw}:${th}:force_original_aspect_ratio=decrease`, `pad=${tw}:${th}:(ow-iw)/2:(oh-ih)/2:color=gray`].filter(Boolean).join(",");
  moments.forEach((m, k) => {
    const target = T0 + m * 1000;
    let pick = frames[0];
    for (const f of frames) if (f.ms <= target) pick = f; else break;
    const file = path.join(dir, String(k + 1).padStart(3, "0") + ".png");
    run("ffmpeg", ["-y", "-loglevel", "error", "-i", path.join(dir, "raw", String(pick.i).padStart(4, "0") + ".png"), "-vf", vf, file]);
    tiles.push({ moment_s: m, frame_age_ms: Math.round(Math.max(0, target - pick.ms)) });
  });
  fs.rmSync(path.join(dir, "raw"), { recursive: true, force: true });
  return tiles;
}

let report;
try {
  report = { viewport: `${vw}x${vh}`, moments_s: moments, ref: await record("ref", opt.ref), build: await record("build", opt.build) };
} finally {
  await browser.close();
}

const K = moments.length;
const files = side => moments.map((_, k) => path.join(out, side, String(k + 1).padStart(3, "0") + ".png"));
const inputs = [...files("ref"), ...files("build")].flatMap(f => ["-i", f]);
const row = from => Array.from({ length: K }, (_, j) => `[${from + j}]`).join("") + `hstack=inputs=${K}`;
run("ffmpeg", ["-y", "-loglevel", "error", ...inputs, "-filter_complex", `${row(0)}[a];${row(K)}[b];[a][b]vstack=inputs=2`, "-frames:v", "1", path.join(out, "strip.png")]);
report.page_errors = errors;
fs.writeFileSync(path.join(out, "report.json"), JSON.stringify(report, null, 1));

console.log(`strip: ${path.join(out, "strip.png")}  (top: reference, bottom: build)`);
console.log(`moments (s): ${moments.map(m => m.toFixed(2)).join("  ")}`);
for (const side of ["ref", "build"]) {
  const age = Math.max(...report[side].map(t => t.frame_age_ms));
  console.log(`${side}: max frame age ${age} ms` + (age > 100 ? "  <- nothing new painted for a while; fine if it was at rest" : ""));
}
const errs = [...errors.ref.map(e => "ref: " + e), ...errors.build.map(e => "build: " + e)];
console.log(errs.length ? "PAGE ERRORS:\n" + errs.join("\n") : "no page errors");
