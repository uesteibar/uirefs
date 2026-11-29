/* uirefs web UI: grid, filters, detail panel, and the pages (#/inbox, #/setup, /share). No build step, no framework.
   State: ?type=&tag=&q= and #/r/<id>. */
import { $, $$, esc, calm, phone, hostOf, ICON, TYPE_LABEL, api, copyText, toast, placeThumb, killHTML, onKill, disarm, isArmed } from "./util.js";
import * as bench from "./workbench.js";
import * as palette from "./palette.js";
import { renderInbox, renderSetup, renderShare, refreshDot, stopInbox } from "./pages.js";

const top = $(".top"), grid = $("main.grid"), panel = $(".panel"), pscroll = $(".pscroll"), ptype = $(".ptype");
const scrim = $(".scrim"), rail = $(".rail"), find = $(".find"), searchIn = $("#q"), typeSeg = $(".types");
const typeBtns = $$("button", typeSeg), page = $("main.page");

const params = new URLSearchParams(location.search);
const state = { type: params.get("type") || "", tag: params.get("tag") || "", q: params.get("q") || "", items: [] };

const details = new Map();   // id -> detail, once fetched
const gone = new Set();      // ids removed optimistically, hidden until the server answers
let seq = 0, panelId = null, pushed = false, focusBack = null, firstPaint = true, editing = null;

/* ---------- URLs ---------- */
function filterQuery() {
  const p = new URLSearchParams();
  if (state.type) p.set("type", state.type);
  if (state.tag) p.set("tag", state.tag);
  if (state.q.trim()) p.set("q", state.q.trim());
  return p;
}
const syncURL = () => {
  const qs = filterQuery().toString();
  history.replaceState(history.state, "", location.pathname + (qs ? "?" + qs : "") + location.hash);
};
const hashId = () => { const m = location.hash.match(/^#\/r\/(.+)$/); return m ? decodeURIComponent(m[1]) : null; };
const PAGES = { "#/inbox": "inbox", "#/setup": "setup" };
const visible = () => state.items.filter(it => !gone.has(it.id));

/* ---------- data ---------- */
async function load() {
  const mine = ++seq;
  try {
    const r = await fetch("/api/references?" + filterQuery(), { cache: "no-store" });
    if (!r.ok) throw new Error(String(r.status));
    const body = await r.json();
    if (mine !== seq) return;
    state.items = Array.isArray(body.items) ? body.items : [];
    renderGrid(firstPaint ? "enter" : "morph");
    firstPaint = false;
    if (panelId) updateNav();
    grid.setAttribute("aria-busy", "false");
  } catch {
    if (mine !== seq) return;
    toast("Could not load references. Check the service and retry.");
  }
}

/* Refresh the tag rail for the current type. Returns false when the chosen tag is not there any more. */
async function loadTags() {
  const p = new URLSearchParams();
  if (state.type) p.set("type", state.type);
  try {
    const r = await fetch("/api/tags?" + p, { cache: "no-store" });
    if (!r.ok) throw new Error(String(r.status));
    const names = ((await r.json()).tags || []).map(t => t.name);
    const kept = !state.tag || names.includes(state.tag);
    // Concept tags are one-off sentences; they stay searchable and clickable in the detail, not in the rail.
    const shown = names.filter(n => !n.startsWith("concept:"));
    if (state.tag && !shown.includes(state.tag)) shown.unshift(state.tag);
    renderRail(shown);
    return kept;
  } catch {
    return true;
  }
}

async function loadDetail(id) {
  const r = await fetch("/api/references/" + encodeURIComponent(id), { cache: "no-store" });
  if (!r.ok) throw new Error(String(r.status));
  const d = await r.json();
  details.set(id, d);
  return d;
}

/* ---------- tag rail ---------- */
const tagLabel = n => n.startsWith("concept:") ? n.slice(8) : n;
function chip(n, pressed) {
  return `<button type="button" class="chip" data-tag="${esc(n)}" aria-pressed="${pressed}">${esc(tagLabel(n))}<span class="x" aria-hidden="true">${ICON.x}</span></button>`;
}
function renderRail(names) {
  rail.innerHTML = names.map(n => chip(n, n === state.tag)).join("");
  railFades();
}
function railFades() {
  const max = rail.scrollWidth - rail.clientWidth;
  rail.classList.toggle("l", rail.scrollLeft > 2);
  rail.classList.toggle("r", rail.scrollLeft < max - 2);
}
function setTag(tag, from) {
  state.tag = tag;
  for (const c of $$(".chip", rail)) c.setAttribute("aria-pressed", String(c.dataset.tag === tag));
  if (tag && !$(`.chip[data-tag="${CSS.escape(tag)}"]`, rail)) rail.insertAdjacentHTML("afterbegin", chip(tag, true));
  const on = tag && $(`.chip[data-tag="${CSS.escape(tag)}"]`, rail);
  if (on) {
    on.classList.remove("pop"); void on.offsetWidth; on.classList.add("pop");
    if (from !== "rail") on.scrollIntoView({ behavior: calm() ? "auto" : "smooth", inline: "center", block: "nearest" });
  }
  syncURL();
  load();
}

/* ---------- grid ---------- */
function card(it, i) {
  const thumb = it.thumb ? `<img src="${esc(it.thumb)}" alt="" loading="${i < 12 ? "eager" : "lazy"}" decoding="async">`
    : `<span class="tile"><span>${esc(TYPE_LABEL[it.type] || it.type)}</span></span>`;
  const kinds = ["demo", "clip"].filter(k => (it.kinds || []).includes(k));
  const marks = kinds.length ? `<span class="marks">${kinds.map(k => `<span class="mark-k k-${k}">${k === "demo" ? "Demo" : "Clip"}</span>`).join("")}</span>` : "";
  const host = it.source && it.source.url ? hostOf(it.source.url) : "";
  const sub = [TYPE_LABEL[it.type] || it.type, host].filter(Boolean).map(esc).join(" · ");
  return `<article class="card" data-id="${esc(it.id)}" style="--i:${i};view-transition-name:c-${esc(it.id)}">
    <a class="open" href="#/r/${encodeURIComponent(it.id)}">
      <span class="thumb">${thumb}${marks}</span>
      <span class="meta"><span class="name">${esc(it.title)}</span><span class="sub">${sub}</span></span>
    </a>
  </article>`;
}

function skeleton(n = 8) {
  grid.innerHTML = Array.from({ length: n }, (_, i) =>
    `<div class="card sk" style="--i:${i}" aria-hidden="true"><span class="thumb"></span><span class="meta" style="display:block;padding:11px 3px 0"><span class="name" style="display:block"></span><span class="sub"></span></span></div>`).join("");
  grid.classList.add("enter");
}

function paintGrid() {
  const items = visible();
  if (!items.length) {
    const filtered = !!(state.q.trim() || state.type || state.tag);
    grid.innerHTML = `<div class="empty"><span class="glyph" aria-hidden="true"><i></i><i></i><i></i><i></i></span>
      <p>${filtered ? "Nothing matches." : "No references yet."}</p>${filtered ? `<button type="button" data-reset>Clear filters</button>` : ""}</div>`;
    return;
  }
  grid.innerHTML = items.map(card).join("");
  for (const img of $$("img", grid)) if (img.complete && img.naturalWidth) img.classList.add("ld");
}

/* "enter": cards rise in a short stagger. "morph": a view transition moves the cards that stay. */
function renderGrid(mode = "morph") {
  grid.classList.toggle("enter", mode === "enter");
  if (mode === "morph" && document.startViewTransition && !calm() && grid.children.length && !grid.querySelector(".sk")) {
    document.startViewTransition(paintGrid);
  } else paintGrid();
}
grid.addEventListener("load", e => { if (e.target.tagName === "IMG") e.target.classList.add("ld"); }, true);
grid.addEventListener("error", e => { if (e.target.tagName === "IMG") e.target.classList.add("ld"); }, true);

/* ---------- panel ---------- */
function stageHTML(d) {
  const byRole = a => (a.role === "primary" ? 0 : 1);
  const images = (d.assets || []).filter(a => a.kind === "image").sort((a, b) => byRole(a) - byRole(b));
  const demos = (d.assets || []).filter(a => a.kind === "demo");
  const clips = (d.assets || []).filter(a => a.kind === "clip");
  const views = [];
  if (demos.length) views.push(["demo", "Demo", demos.map(a => bench.demoHTML(a, d.title)).join("")]);
  if (images.length) views.push(["images", images.length > 1 ? "Images" : "Image", `<div class="car">` + images.map(a =>
      `<figure><img src="${esc(a.url)}" alt="${esc(a.caption || d.title)}" decoding="async">${a.caption ? `<figcaption>${esc(a.caption)}</figcaption>` : ""}</figure>`).join("") + `</div>`
      + (images.length > 1 ? `<div class="dots">${images.map((_, i) => `<button type="button" aria-label="Image ${i + 1}" aria-current="${i === 0}"></button>`).join("")}</div>` : "")]);
  if (clips.length) views.push(["clip", "Clip", clips.map(a => `<video class="clip" src="${esc(a.url)}" controls preload="metadata" playsinline></video>`).join("")]);
  if (demos.length && clips.length) views.push(["compare", "Compare", bench.compareHTML(demos[0], clips[0], d.title)]);
  if (!views.length) return "";
  const tabs = views.length > 1 ? `<div class="seg" role="tablist" aria-label="Media"><span class="thumb" aria-hidden="true"></span>`
    + views.map(([k, label], i) => `<button type="button" role="tab" data-view="${k}" aria-selected="${i === 0}">${label}</button>`).join("") + `</div>` : "";
  return `<section class="stage">${tabs}` + views.map(([k, , html], i) => `<div class="view" data-view="${k}"${i ? " hidden" : ""}>${html}</div>`).join("") + `</section>`;
}

function panelHTML(id, d) {
  const item = state.items.find(i => i.id === id) || null;
  const src = d || item;
  const title = src ? src.title : "";
  ptype.textContent = src ? (TYPE_LABEL[src.type] || src.type) : "";
  $("[data-edit]", panel).hidden = !d;
  let h = `<div class="head">${headHTML(src || { title })}</div>`;
  if (!d) return h + `<div class="wait"></div>`;
  h += stageHTML(d);
  h += `<div class="info">${infoHTML(d)}</div>`;
  let when = "";
  if (d.created_at) { const t = new Date(d.created_at); if (!isNaN(t)) when = `<time datetime="${esc(d.created_at)}">Saved ${t.toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" })}</time>`; }
  h += `<div class="foot">${when || "<span></span>"}<div class="foot-actions"><button type="button" class="tbtn" data-copy aria-label="Copy link to this reference">${ICON.link}<span>Copy link</span></button>${killHTML(d.id)}</div></div>`;
  return h;
}

function headHTML(src) {
  let h = `<h2 class="ptitle">${esc(src.title)}</h2>`;
  const url = src.source && src.source.url;
  if (url) h += `<div class="src"><a href="${esc(url)}" target="_blank" rel="noopener" title="${esc(url)}">${esc(hostOf(url) || url)}${ICON.out}</a>${src.locator ? `<span>${esc(src.locator)}</span>` : ""}</div>`;
  return h;
}

function infoHTML(d) {
  let h = "";
  if (d.note) h += `<div class="note"><h3>Note</h3><p>${esc(d.note)}</p></div>`;
  if (d.description) h += `<p class="desc">${esc(d.description)}</p>`;
  if (d.behavior) h += `<div class="beh"><h3>Behavior</h3><p>${esc(d.behavior)}</p></div>`;
  const tags = d.tags || [], concepts = tags.filter(t => t.startsWith("concept:")), plain = tags.filter(t => !t.startsWith("concept:"));
  if (concepts.length) h += `<div class="concept"><h3>Concept</h3>${concepts.map(t => `<button type="button" data-ftag="${esc(t)}" title="Show references with this concept">${esc(tagLabel(t))}</button>`).join("")}</div>`;
  if (plain.length) h += `<div class="tags">` + plain.map(t => `<button type="button" class="chip" data-ftag="${esc(t)}" title="Show references tagged ${esc(t)}">${esc(t)}</button>`).join("") + `</div>`;
  return h;
}

/* ---------- inline edit: one form over title, note, description, behavior and tags ---------- */
let allTags = null;
const FIELDS = ["title", "note", "description", "behavior"];

function editHTML(d) {
  const area = (name, label, rows, ph = "") => `<label class="fld"><span>${label}</span><textarea name="${name}" rows="${rows}" placeholder="${esc(ph)}">${esc(d[name] || "")}</textarea></label>`;
  return `<form class="edit" novalidate>
    <label class="fld"><span>Title</span><input name="title" required value="${esc(d.title)}" autocomplete="off"></label>
    <p class="ferr" role="alert" hidden></p>
    ${area("note", "Note", 2, "Why you saved it")}
    ${area("description", "Description", 4)}
    ${area("behavior", "Behavior", 4)}
    <div class="fld"><span id="tags-l">Tags</span>
      <div class="tagbox">${(d.tags || []).map(tagEditChip).join("")}<input class="tagin" aria-labelledby="tags-l" role="combobox" aria-expanded="false" aria-controls="tag-sugg" aria-autocomplete="list" placeholder="Add a tag" autocomplete="off" spellcheck="false"></div>
      <ul class="sugg" id="tag-sugg" role="listbox" hidden></ul></div>
    <div class="eact"><span class="ekeys">⌘↵ to save · esc to cancel</span><button type="button" class="tbtn" data-cancel>Cancel</button><button type="submit" class="pri">Save</button></div>
  </form>`;
}
const tagEditChip = t => `<span class="tchip" data-t="${esc(t)}">${esc(t)}<button type="button" aria-label="Remove tag ${esc(t)}">${ICON.x}</button></span>`;

function startEdit() {
  const d = details.get(panelId);
  if (!d || editing) return;
  collapseDemo();
  editing = d.id;
  const head = $(".head", pscroll);
  head.insertAdjacentHTML("afterend", editHTML(d));
  for (const el of $$(".head, .stage, .info, .foot", pscroll)) el.hidden = true;
  $("[data-edit]", panel).hidden = true;
  const f = $("form.edit", pscroll);
  f.title.focus();
  wireTags(f);
  if (!allTags) api("GET", "/api/tags").then(b => { allTags = (b.tags || []).map(t => t.name); }).catch(() => { allTags = []; });
}

function endEdit() {
  const f = $("form.edit", pscroll);
  if (f) f.remove();
  editing = null;
  for (const el of $$(".head, .stage, .info, .foot", pscroll)) el.hidden = false;
  $("[data-edit]", panel).hidden = !details.has(panelId);
}

async function saveEdit(f) {
  const d = details.get(editing), err = $(".ferr", f);
  const next = Object.fromEntries(FIELDS.map(k => [k, f[k].value.trim()]));
  next.tags = $$(".tchip", f).map(c => c.dataset.t);
  const pending = f.querySelector(".tagin").value.trim().toLowerCase();
  if (pending && !next.tags.includes(pending)) next.tags.push(pending);
  if (!next.title) { err.textContent = "The title cannot be empty."; err.hidden = false; f.title.focus(); return; }
  const patch = {};
  for (const k of FIELDS) if (next[k] !== (d[k] || "")) patch[k] = next[k];
  if (next.tags.join("\n") !== (d.tags || []).join("\n")) patch.tags = next.tags;
  if (!Object.keys(patch).length) { endEdit(); return; }
  const btn = $(".pri", f);
  btn.disabled = true;
  try {
    const nd = await api("PATCH", "/api/references/" + encodeURIComponent(d.id), patch);
    details.set(d.id, nd);
    const it = state.items.find(i => i.id === d.id);
    if (it) { it.title = nd.title; it.description = nd.description; it.tags = nd.tags; }
    endEdit();
    $(".head", pscroll).innerHTML = headHTML(nd);
    $(".info", pscroll).innerHTML = infoHTML(nd);
    paintGrid();
    if ("tags" in patch) { allTags = null; loadTags(); }
    toast("Saved");
  } catch (e) {
    btn.disabled = false;
    err.textContent = `Not saved. ${e.message || ""}`.trim();
    err.hidden = false;
  }
}

function wireTags(f) {
  const box = $(".tagbox", f), input = $(".tagin", f), sugg = $(".sugg", f);
  let opts = [], on = -1;
  const has = t => $$(".tchip", box).some(c => c.dataset.t === t);
  const add = t => {
    t = t.trim().toLowerCase();
    if (t && !has(t)) input.insertAdjacentHTML("beforebegin", tagEditChip(t));
    input.value = "";
    show();
  };
  const show = () => {
    const q = input.value.trim().toLowerCase();
    opts = q && allTags ? allTags.filter(t => t.includes(q) && !has(t)).slice(0, 6) : [];
    on = opts.length ? 0 : -1;
    sugg.innerHTML = opts.map((t, i) => `<li role="option" id="ts-${i}" data-t="${esc(t)}" aria-selected="${i === on}">${esc(t)}</li>`).join("");
    sugg.hidden = !opts.length;
    input.setAttribute("aria-expanded", String(!!opts.length));
    if (on >= 0) input.setAttribute("aria-activedescendant", "ts-" + on); else input.removeAttribute("aria-activedescendant");
  };
  const move = d => {
    if (!opts.length) return;
    on = (on + d + opts.length) % opts.length;
    $$("li", sugg).forEach((li, i) => li.setAttribute("aria-selected", String(i === on)));
    input.setAttribute("aria-activedescendant", "ts-" + on);
  };
  input.addEventListener("input", show);
  input.addEventListener("keydown", e => {
    if (e.key === "ArrowDown") { e.preventDefault(); move(1); }
    else if (e.key === "ArrowUp") { e.preventDefault(); move(-1); }
    else if ((e.key === "Enter" && !(e.metaKey || e.ctrlKey)) || e.key === ",") {
      if (!input.value.trim()) return;
      e.preventDefault();
      add(on >= 0 ? opts[on] : input.value);
    } else if (e.key === "Backspace" && !input.value) { const last = $$(".tchip", box).pop(); if (last) last.remove(); }
    else if (e.key === "Escape" && opts.length) { e.stopPropagation(); e.preventDefault(); opts = []; sugg.hidden = true; input.setAttribute("aria-expanded", "false"); }
  });
  input.addEventListener("blur", () => setTimeout(() => { sugg.hidden = true; input.setAttribute("aria-expanded", "false"); }, 150));
  sugg.addEventListener("mousedown", e => { const li = e.target.closest("li"); if (li) { e.preventDefault(); add(li.dataset.t); input.focus(); } });
  box.addEventListener("click", e => {
    const x = e.target.closest(".tchip button");
    if (x) { x.parentElement.remove(); input.focus(); return; }
    if (e.target === box) input.focus();
  });
}

function renderPanel(id, dir = "") {
  const d = details.get(id);
  editing = null;
  pscroll.classList.remove("next", "prev");
  pscroll.innerHTML = panelHTML(id, d);
  if (dir) { void pscroll.offsetWidth; pscroll.classList.add(dir); }
  pscroll.scrollTop = 0;
  updateNav();
  const tabs = $(".stage .seg", pscroll);
  if (tabs) requestAnimationFrame(() => placeThumb(tabs, false));
  // Demos start once the panel has arrived, so the slide stays smooth.
  const first = $(".view:not([hidden]) iframe[data-src]", pscroll);
  if (first) setTimeout(() => startDemos($(".view:not([hidden])", pscroll)), panel.dataset.shown ? 60 : 420);
}

function startDemos(view) {
  for (const f of $$("iframe[data-src]", view)) { f.src = f.dataset.src; f.removeAttribute("data-src"); }
  bench.watch(view);
}

function updateNav() {
  const ids = visible().map(it => it.id), i = ids.indexOf(panelId);
  $('[data-step="-1"]', panel).disabled = i <= 0;
  $('[data-step="1"]', panel).disabled = i < 0 || i >= ids.length - 1;
}

async function showPanel(id, dir = "") {
  const changed = panelId !== id;
  panelId = id;
  if (phone()) document.documentElement.style.setProperty("--sy", (scrollY + innerHeight / 2) + "px");
  document.body.classList.add("open");
  panel.removeAttribute("inert");
  panel.setAttribute("aria-hidden", "false");
  if (changed) {
    renderPanel(id, dir);
    if (calm()) panel.focus({ preventScroll: true });
    else requestAnimationFrame(() => { if (!palette.isOpen()) panel.focus({ preventScroll: true }); });
    setTimeout(() => { if (panelId) panel.dataset.shown = "1"; }, 450);
  }
  if (details.has(id)) return;
  try {
    await loadDetail(id);
    if (panelId === id) renderPanel(id);
  } catch {
    if (panelId === id) pscroll.innerHTML = `<h2 class="ptitle">${esc((state.items.find(i => i.id === id) || {}).title || "")}</h2><p class="nope">Not found.</p>`;
  }
}

function hidePanel() {
  panelId = null;
  editing = null;
  delete panel.dataset.shown;
  collapseDemo();
  document.body.classList.remove("open");
  panel.setAttribute("inert", "");
  panel.setAttribute("aria-hidden", "true");
  pushed = false;
  setTimeout(() => { if (!panelId) pscroll.replaceChildren(); }, 600);
  if (focusBack && focusBack.isConnected) focusBack.focus({ preventScroll: true });
  focusBack = null;
}

/* User asked to close: undo our own history entry, or drop the hash of a deep link. */
function closePanel() {
  if (!panelId) return;
  if (pushed) { pushed = false; history.back(); }
  else { history.replaceState(history.state, "", location.pathname + location.search); hidePanel(); }
}

/* open a reference from elsewhere (the palette), with our own history entry so Close goes back */
function openRef(id) {
  focusBack = null;
  if (location.hash !== "#/r/" + encodeURIComponent(id)) { pushed = !document.body.dataset.page; location.hash = "#/r/" + encodeURIComponent(id); }
  else showPanel(id);
}

function onRoute() {
  const id = hashId(), pg = PAGES[location.hash] || "";
  if (pg) { if (panelId) hidePanel(); showPage(pg); return; }
  if (document.body.dataset.page) showPage("");
  if (id) showPanel(id);
  else hidePanel();
}

/* the pages replace the grid; the brand goes back to it */
function showPage(pg) {
  const was = document.body.dataset.page || "";
  if (pg) document.body.dataset.page = pg; else delete document.body.dataset.page;
  grid.hidden = !!pg;
  page.hidden = !pg;
  if (pg === "inbox") renderInbox(page);
  else if (pg === "setup") renderSetup(page);
  else { stopInbox(); page.replaceChildren(); if (was) { requestAnimationFrame(() => placeThumb(typeSeg, false)); railFades(); } }
  if (pg !== was) scrollTo(0, 0);
  for (const a of $$(".ibx")) a.setAttribute("aria-current", String(pg === "inbox"));
}

function step(delta) {
  if (!panelId) return;
  collapseDemo();
  const ids = visible().map(it => it.id);
  const next = ids[ids.indexOf(panelId) + delta];
  if (!next) return;
  history.replaceState(history.state, "", "#/r/" + encodeURIComponent(next));
  showPanel(next, delta > 0 ? "next" : "prev");
  const c = $(`.card[data-id="${CSS.escape(next)}"]`, grid);
  if (c) { focusBack = $("a.open", c); if (!phone()) c.scrollIntoView({ block: "nearest", behavior: calm() ? "auto" : "smooth" }); }
}

/* demo: expand to the viewport with a FLIP, so it grows out of its place */
function toggleDemo(wrap) {
  const before = wrap.getBoundingClientRect();
  const full = wrap.classList.toggle("full");
  const btn = $("[data-expand]", wrap);
  btn.innerHTML = full ? `${ICON.shrink}<span>Collapse</span>` : `${ICON.expand}<span>Expand</span>`;
  if (calm()) return;
  const after = wrap.getBoundingClientRect();
  wrap.animate([
    { transform: `translate(${before.left - after.left}px, ${before.top - after.top}px) scale(${before.width / after.width}, ${before.height / after.height})`, transformOrigin: "0 0" },
    { transform: "none", transformOrigin: "0 0" },
  ], { duration: 520, easing: "cubic-bezier(.32,.72,0,1)" });
}
function collapseDemo() {
  const w = $(".demo-wrap.full");
  if (w) toggleDemo(w);
}

function zoom(img) {
  const z = document.createElement("div");
  z.className = "zoom";
  z.tabIndex = -1;
  z.innerHTML = `<img src="${esc(img.currentSrc || img.src)}" alt="${esc(img.alt)}">`;
  const back = document.activeElement;
  let closed = false;
  const close = () => {
    if (closed) return;
    closed = true;
    z.classList.add("out");
    setTimeout(() => { z.remove(); removeEventListener("keydown", onKey, true); }, 200);
    (back && back !== document.body && back.isConnected ? back : panel).focus({ preventScroll: true });
  };
  /* the open lightbox owns the keyboard: no shortcut runs behind it, scroll keys keep their default */
  const onKey = e => {
    e.stopPropagation();
    if (e.key === "Escape") { e.preventDefault(); close(); }
    else if (e.key === "Tab") e.preventDefault();
  };
  z.addEventListener("click", close);
  addEventListener("keydown", onKey, true);
  document.body.append(z);
  z.focus({ preventScroll: true });
}

async function copyLink(id) {
  const url = location.origin + "/r/" + encodeURIComponent(id);
  toast(await copyText(url) ? "Link copied" : "Could not copy the link.");
}

async function doDelete(id) {
  const idx = state.items.findIndex(i => i.id === id);
  const removed = idx >= 0 ? state.items[idx] : null;
  if (panelId === id) closePanel();
  const el = $(`.card[data-id="${CSS.escape(id)}"]`, grid);
  if (el && !calm()) { el.classList.add("leaving"); await new Promise(r => setTimeout(r, 260)); }
  gone.add(id);
  if (removed) state.items.splice(state.items.indexOf(removed), 1);
  renderGrid("morph");
  try {
    try { await api("DELETE", "/api/references/" + encodeURIComponent(id)); }
    catch (err) { if (err.status !== 404) throw err; }
    details.delete(id);
    toast("Deleted");
  } catch (err) {
    gone.delete(id);
    if (removed) state.items.splice(Math.min(idx, state.items.length), 0, removed);
    renderGrid("morph");
    toast(`Not deleted. ${err.message || ""}`.trim());
  }
}

/* ---------- interaction ---------- */
for (const btn of typeBtns) {
  btn.setAttribute("aria-pressed", String((btn.dataset.type || "") === state.type));
  btn.addEventListener("click", async () => {
    if ((btn.dataset.type || "") === state.type) return;
    state.type = btn.dataset.type || "";
    for (const b of typeBtns) b.setAttribute("aria-pressed", String(b === btn));
    placeThumb(typeSeg);
    if (phone()) btn.scrollIntoView({ behavior: calm() ? "auto" : "smooth", inline: "center", block: "nearest" });
    syncURL();
    if (!(await loadTags())) { state.tag = ""; syncURL(); }
    load();
  });
}

rail.addEventListener("click", e => {
  const c = e.target.closest(".chip");
  if (c) setTag(c.dataset.tag === state.tag ? "" : c.dataset.tag, "rail");
});
rail.addEventListener("scroll", railFades, { passive: true });
addEventListener("resize", () => { railFades(); placeThumb(typeSeg, false); const t = $(".stage .seg", pscroll); if (t) placeThumb(t, false); });

/* search */
let qTimer = 0;
const syncFind = () => find.classList.toggle("has-q", !!searchIn.value);
searchIn.addEventListener("input", () => {
  syncFind();
  clearTimeout(qTimer);
  qTimer = setTimeout(() => { state.q = searchIn.value; syncURL(); load(); }, 180);
});
searchIn.addEventListener("keydown", e => {
  if (e.key === "Escape") {
    e.stopPropagation();
    if (searchIn.value) { searchIn.value = ""; syncFind(); state.q = ""; syncURL(); load(); }
    else searchIn.blur();
  }
});
searchIn.addEventListener("blur", () => { if (!searchIn.value) find.classList.remove("wide"); });
$(".clear", find).addEventListener("click", () => { searchIn.value = ""; syncFind(); state.q = ""; syncURL(); load(); searchIn.focus(); });
$(".glass", find).addEventListener("click", () => { find.classList.add("wide"); searchIn.focus(); });
$(".brand").addEventListener("click", e => {
  e.preventDefault();
  if (document.body.dataset.page) { history.pushState(null, "", location.pathname + location.search); onRoute(); return; }
  if (!state.type && !state.tag && !state.q) { scrollTo({ top: 0, behavior: calm() ? "auto" : "smooth" }); return; }
  resetFilters();
});

async function resetFilters() {
  state.type = ""; state.tag = ""; state.q = "";
  searchIn.value = ""; syncFind(); find.classList.remove("wide");
  for (const b of typeBtns) b.setAttribute("aria-pressed", String(!b.dataset.type));
  placeThumb(typeSeg);
  syncURL();
  await loadTags();
  load();
}

grid.addEventListener("click", e => {
  if (e.target.closest("[data-reset]")) { resetFilters(); return; }
  const open = e.target.closest("a.open");
  if (open) { disarm(); focusBack = open; if (location.hash !== open.getAttribute("href")) pushed = true; }
});

panel.addEventListener("click", e => {
  if (onKill(e, doDelete)) return;
  if (bench.onClick(e)) return;
  if (e.target.closest("[data-close]")) { closePanel(); return; }
  if (e.target.closest("[data-edit]")) { startEdit(); return; }
  if (e.target.closest("[data-cancel]")) { endEdit(); $("[data-edit]", panel).focus(); return; }
  const st = e.target.closest("[data-step]");
  if (st) { step(Number(st.dataset.step)); return; }
  const ex = e.target.closest("[data-expand]");
  if (ex) { toggleDemo(ex.closest(".demo-wrap")); return; }
  if (e.target.closest("[data-copy]")) { copyLink(panelId); return; }
  const tab = e.target.closest("[data-view][role=tab]");
  if (tab) {
    const seg = tab.parentElement;
    for (const b of $$("[role=tab]", seg)) b.setAttribute("aria-selected", String(b === tab));
    placeThumb(seg);
    collapseDemo();
    for (const v of $$(".view", pscroll)) v.hidden = v.dataset.view !== tab.dataset.view;
    const v = $(`.view[data-view="${tab.dataset.view}"]`, pscroll);
    startDemos(v);
    for (const vid of $$("video", pscroll)) if (!v.contains(vid)) vid.pause();
    const cv = $(".cmp video", v);
    if (cv) { cv.currentTime = 0; cv.play().catch(() => {}); }
    return;
  }
  const dot = e.target.closest(".dots button");
  if (dot) {
    const car = $(".car", pscroll), i = $$(".dots button", pscroll).indexOf(dot);
    car.scrollTo({ left: i * (car.clientWidth + 12), behavior: calm() ? "auto" : "smooth" });
    return;
  }
  const img = e.target.closest(".car img");
  if (img) { zoom(img); return; }
  const ft = e.target.closest("[data-ftag]");
  if (ft) {
    const t = ft.dataset.ftag;
    closePanel();
    if (state.type) {
      state.type = "";
      for (const b of typeBtns) b.setAttribute("aria-pressed", String(!b.dataset.type));
      placeThumb(typeSeg);
      loadTags().then(() => setTag(t));
    } else setTag(t);
  }
});
pscroll.addEventListener("scroll", e => {
  const car = e.target.closest && e.target.classList && e.target.classList.contains("car") ? e.target : null;
  if (!car) return;
  const i = Math.round(car.scrollLeft / (car.clientWidth + 12));
  $$(".dots button", pscroll).forEach((b, j) => b.setAttribute("aria-current", String(j === i)));
}, { capture: true, passive: true });

panel.addEventListener("submit", e => { if (e.target.matches("form.edit")) { e.preventDefault(); saveEdit(e.target); } });
panel.addEventListener("keydown", e => {
  const f = e.target.closest && e.target.closest("form.edit");
  if (!f) return;
  if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); f.requestSubmit(); }
});

scrim.addEventListener("click", closePanel);

addEventListener("keydown", e => {
  if (palette.isOpen()) return;
  if (e.key === "Escape") {
    if (isArmed()) { e.preventDefault(); disarm(); return; }
    if ($(".demo-wrap.full")) { e.preventDefault(); collapseDemo(); return; }
    if (editing) { e.preventDefault(); endEdit(); $("[data-edit]", panel).focus(); return; }
    if (panelId) { e.preventDefault(); closePanel(); }
    return;
  }
  if (e.key === "k" && (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey) {
    e.preventDefault();
    palette.open(openRef);
    return;
  }
  const typing = e.target.matches && e.target.matches("input, textarea, select, video, audio, [contenteditable]");
  if (!typing && e.key === "/" && !document.body.dataset.page) {
    e.preventDefault();
    if (panelId) closePanel();
    find.classList.add("wide");
    searchIn.focus(); searchIn.select();
    return;
  }
  if (typing || !panelId || editing) return;
  if (e.key === "ArrowRight") { e.preventDefault(); step(1); }
  else if (e.key === "ArrowLeft") { e.preventDefault(); step(-1); }
});

/* header: hairline once scrolled; on the phone it hides on the way down and returns on the way up */
{
  let lastY = scrollY, ticking = false;
  addEventListener("scroll", () => {
    if (ticking) return;
    ticking = true;
    requestAnimationFrame(() => {
      const y = scrollY;
      top.classList.toggle("scrolled", y > 4);
      if (phone() && !document.body.classList.contains("open")) {
        if (y > lastY + 6 && y > 120 && !find.contains(document.activeElement)) top.classList.add("hide");
        else if (y < lastY - 6 || y < 120) top.classList.remove("hide");
      }
      lastY = y; ticking = false;
    });
  }, { passive: true });
}

/* ---------- phone sheet: drag down to close, with velocity and a scrim that follows ---------- */
{
  let y0 = null, dy = 0, t0 = 0, last = 0, lastT = 0, v = 0, fromContent = false;
  const start = e => {
    if (!phone() || !panelId || $(".demo-wrap.full")) return;
    const onBar = e.target.closest(".grab, .pbar");
    fromContent = !onBar && pscroll.contains(e.target) && pscroll.scrollTop <= 0 && !e.target.closest(".car, iframe, video");
    if (!onBar && !fromContent) return;
    y0 = e.touches[0].clientY; dy = 0; t0 = lastT = performance.now(); last = y0; v = 0;
  };
  const move = e => {
    if (y0 == null) return;
    const y = e.touches[0].clientY, now = performance.now();
    let d = y - y0;
    if (fromContent && d < 0) { y0 = null; return; }
    dy = d > 0 ? d : d / 4;                                 // rubber band upwards
    v = (y - last) / Math.max(1, now - lastT); last = y; lastT = now;
    if (fromContent && d > 0 && e.cancelable) e.preventDefault();
    panel.classList.add("drag");
    panel.style.transform = `translateY(${dy}px)`;
    scrim.style.transition = "none";
    scrim.style.opacity = String(Math.max(0, 1 - dy / (panel.offsetHeight * .9)));
  };
  const end = () => {
    if (y0 == null) return;
    panel.classList.remove("drag");
    panel.style.transform = "";
    scrim.style.transition = ""; scrim.style.opacity = "";
    const far = dy > 120 || (v > .55 && dy > 24);
    y0 = null; dy = 0;
    if (far) closePanel();
  };
  panel.addEventListener("touchstart", start, { passive: true });
  panel.addEventListener("touchmove", move, { passive: false });
  panel.addEventListener("touchend", end);
  panel.addEventListener("touchcancel", end);
}

/* ---------- boot ---------- */
if ("serviceWorker" in navigator && window.isSecureContext) navigator.serviceWorker.register("/sw.js").catch(() => {});
$(".ibx").addEventListener("click", () => { if (location.hash === "#/inbox") renderInbox(page); });
if (location.pathname === "/share") {
  document.body.dataset.page = "share";
  page.hidden = false;
  renderShare(page);
} else boot();

function boot() {
searchIn.value = state.q;
syncFind();
if (state.q && phone()) find.classList.add("wide");
skeleton(phone() ? 6 : 12);
document.fonts.ready.then(() => placeThumb(typeSeg, false));
placeThumb(typeSeg, false);
addEventListener("hashchange", onRoute);
loadTags();
load();
onRoute();
refreshDot();
setInterval(() => { if (!document.hidden) refreshDot(); }, 60000);
}
