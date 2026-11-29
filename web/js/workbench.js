/* Demo workbench: viewport, replay, pause and speed through the demo controller (docs/v2.md section 6),
   and Compare (demo and clip side by side, one speed). The demo stays in <iframe sandbox="allow-scripts">. */
import { $, $$, esc, ICON, press, placeThumb } from "./util.js";

const RATES = [0.25, 0.5, 1];
const rateLabel = r => (r === 0.25 ? "0.25×" : r === 0.5 ? "0.5×" : "1×");

const speedSeg = () => `<div class="seg speed" role="group" aria-label="Speed"><span class="thumb" aria-hidden="true"></span>`
  + RATES.map(r => `<button type="button" data-rate="${r}" aria-pressed="${r === 1}">${rateLabel(r)}</button>`).join("") + `</div>`;
const frame = (a, title) =>
  `<div class="box"><iframe class="demo" data-src="${esc(a.url)}" data-u="${esc(a.url)}" sandbox="allow-scripts" title="${esc(title)}" loading="lazy"></iframe></div>`;

export function demoHTML(a, title) {
  return `<div class="demo-wrap" data-vp="fit" data-rate="1">
    <div class="wbar">
      <div class="seg vp" role="group" aria-label="Viewport"><span class="thumb" aria-hidden="true"></span>
        <button type="button" data-vp="fit" aria-pressed="true">Fit</button><button type="button" data-vp="390" aria-pressed="false">390</button><button type="button" data-vp="1440" aria-pressed="false">1440</button></div>
      <div class="ctl">
        <button type="button" class="tbtn" data-pause aria-pressed="false">${ICON.pause}<span>Pause</span></button>
        ${speedSeg()}
      </div>
      <button type="button" class="tbtn" data-replay>${ICON.replay}<span>Replay</span></button>
    </div>
    ${frame(a, title)}
    <div class="tools">
      <button type="button" class="tbtn" data-expand>${ICON.expand}<span>Expand</span></button>
      <a class="tbtn" href="${esc(a.url)}" target="_blank" rel="noopener">${ICON.out}<span>Open in a new tab</span></a>
    </div></div>`;
}

export function compareHTML(demo, clip, title) {
  return `<div class="cmp" data-rate="1">
    <div class="wbar">${speedSeg()}<button type="button" class="tbtn" data-restart>${ICON.replay}<span>Restart both</span></button></div>
    <div class="pair">${frame(demo, title)}<video class="clip" src="${esc(clip.url)}" muted playsinline loop controls preload="auto"></video></div>
  </div>`;
}

const post = (f, msg) => { if (f && f.contentWindow) f.contentWindow.postMessage(msg, "*"); };

/* Apply the wrap's rate and pause state to its demo (and, in Compare, its clip). */
function apply(wrap) {
  const f = $("iframe.demo", wrap), rate = Number(wrap.dataset.rate || 1), paused = wrap.dataset.paused === "1";
  if (wrap.dataset.ready) { post(f, { uirefs: "rate", value: rate }); post(f, { uirefs: paused ? "pause" : "play" }); }
  const v = $("video", wrap);
  if (v) v.playbackRate = rate;
}

/* The iframe keeps the chosen layout width and is scaled down to fit the box. */
function layout(wrap) {
  const box = $(".box", wrap), f = $("iframe", box);
  if (!box || !f) return;
  const vp = wrap.dataset.vp || "fit";
  if (vp === "fit") { f.style.cssText = ""; box.classList.remove("fixed"); return; }
  const w = Number(vp), bw = box.clientWidth, bh = box.clientHeight;
  if (!bw) return;
  const s = Math.min(1, bw / w);
  box.classList.add("fixed");
  f.style.cssText = `width:${w}px;height:${bh / s}px;transform:scale(${s});left:${Math.max(0, (bw - w * s) / 2)}px`;
  f.title = `${f.title.replace(/ \(\d+%\)$/, "")}${s < 1 ? ` (${Math.round(s * 100)}%)` : ""}`;
}

const ro = new ResizeObserver(entries => { for (const e of entries) { const w = e.target.closest(".demo-wrap"); if (w) layout(w); } });
export function watch(root) {
  for (const w of $$(".demo-wrap", root)) { ro.observe($(".box", w)); layout(w); }
  for (const s of $$(".wbar .seg", root)) placeThumb(s, false);
}

function reload(wrap) {
  const f = $("iframe.demo", wrap);
  delete wrap.dataset.ready;
  wrap.classList.remove("ready");
  f.src = f.dataset.u;
}

function restartBoth(cmp) {
  const v = $("video", cmp);
  v.pause();
  v.currentTime = 0;
  cmp.dataset.restart = "1";
  reload(cmp);
  // a demo without the controller never says ready: start the clip anyway
  clearTimeout(cmp._t);
  cmp._t = setTimeout(() => startClip(cmp), 1500);
}
function startClip(cmp) {
  if (!cmp.dataset.restart) return;
  delete cmp.dataset.restart;
  clearTimeout(cmp._t);
  const v = $("video", cmp);
  v.currentTime = 0;
  v.playbackRate = Number(cmp.dataset.rate || 1);
  v.play().catch(() => {});
}

/* Click handling inside the panel. Returns true when the click was a workbench control. */
export function onClick(e) {
  const wrap = e.target.closest(".demo-wrap, .cmp");
  if (!wrap) return false;
  const vp = e.target.closest("[data-vp]");
  if (vp && vp.tagName === "BUTTON") { press(vp.parentElement, vp); wrap.dataset.vp = vp.dataset.vp; layout(wrap); return true; }
  const rt = e.target.closest("[data-rate]");
  if (rt && rt.tagName === "BUTTON") { press(rt.parentElement, rt); wrap.dataset.rate = rt.dataset.rate; apply(wrap); return true; }
  const pz = e.target.closest("[data-pause]");
  if (pz) {
    const paused = wrap.dataset.paused !== "1";
    wrap.dataset.paused = paused ? "1" : "";
    pz.setAttribute("aria-pressed", String(paused));
    pz.innerHTML = paused ? `${ICON.play}<span>Play</span>` : `${ICON.pause}<span>Pause</span>`;
    apply(wrap);
    return true;
  }
  if (e.target.closest("[data-replay]")) {
    wrap.dataset.paused = "";
    const p = $("[data-pause]", wrap);
    if (p) { p.setAttribute("aria-pressed", "false"); p.innerHTML = `${ICON.pause}<span>Pause</span>`; }
    reload(wrap);
    return true;
  }
  if (e.target.closest("[data-restart]")) { restartBoth(wrap); return true; }
  return false;
}

/* The controller in the demo says ready: show the time controls and send the current state. */
addEventListener("message", e => {
  if (!e.data || e.data.uirefs !== "ready") return;
  const f = $$("iframe.demo").find(x => x.contentWindow === e.source);
  if (!f) return;
  const wrap = f.closest(".demo-wrap, .cmp");
  wrap.dataset.ready = "1";
  wrap.classList.add("ready");
  for (const s of $$(".ctl .seg", wrap)) placeThumb(s, false);
  apply(wrap);
  startClip(wrap);
});
