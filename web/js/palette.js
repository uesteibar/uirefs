/* Command palette (⌘K / Ctrl+K): search references as you type, open one, or run an action. */
import { $, $$, esc, api, hostOf, TYPE_LABEL } from "./util.js";

const LIMIT = 8;
let el = null, input = null, list = null, opts = [], active = 0, seq = 0, timer = 0, back = null, go = null;

function build() {
  el = document.createElement("div");
  el.className = "pal";
  el.hidden = true;
  el.innerHTML = `<div class="pbox" role="dialog" aria-modal="true" aria-label="Command palette">
    <div class="pin"><svg viewBox="0 0 20 20" aria-hidden="true"><circle cx="8.6" cy="8.6" r="5.6"/><path d="m13 13 4 4"/></svg>
      <input type="text" role="combobox" aria-expanded="true" aria-controls="pal-list" aria-autocomplete="list" placeholder="Search references" autocomplete="off" spellcheck="false"></div>
    <ul id="pal-list" role="listbox" aria-label="Results"></ul>
    <div class="pkeys" aria-hidden="true"><span><kbd>↑</kbd><kbd>↓</kbd> move</span><span><kbd>↵</kbd> open</span><span><kbd>esc</kbd> close</span></div></div>`;
  document.body.append(el);
  input = $("input", el);
  list = $("ul", el);
  el.addEventListener("mousedown", e => { if (e.target === el) { e.preventDefault(); close(); } });
  input.addEventListener("input", () => { clearTimeout(timer); timer = setTimeout(search, 120); });
  input.addEventListener("keydown", onKey);
  list.addEventListener("mousemove", e => { const li = e.target.closest("[role=option]"); if (li) setActive(Number(li.dataset.i), false); });
  list.addEventListener("click", e => { const li = e.target.closest("[role=option]"); if (li) choose(Number(li.dataset.i)); });
  // keep focus inside the dialog
  el.addEventListener("keydown", e => { if (e.key === "Tab") { e.preventDefault(); input.focus(); } });
}

let refsCache = [];
async function search() {
  const mine = ++seq, q = input.value.trim();
  const p = new URLSearchParams({ limit: String(LIMIT) });
  if (q) p.set("q", q);
  try {
    const body = await api("GET", "/api/references?" + p);
    if (mine !== seq) return;
    refsCache = body.items || [];
  } catch { if (mine === seq) refsCache = []; }
  paint(refsCache);
}

function paint(refs) {
  opts = [];
  for (const r of refs) opts.push({ ref: r, label: r.title, hint: [TYPE_LABEL[r.type] || r.type, r.source && hostOf(r.source.url)].filter(Boolean).join(" · "), run: () => go(r.id) });
  list.innerHTML = opts.length ? opts.map((o, i) => `<li role="option" id="pal-${i}" data-i="${i}" aria-selected="false" class="ref">
      ${o.ref.thumb ? `<img src="${esc(o.ref.thumb)}" alt="">` : `<span class="pth" aria-hidden="true"></span>`}
      <span class="plab">${esc(o.label)}</span><span class="phint">${esc(o.hint)}</span></li>`).join("")
    : `<li class="pnone">No matches</li>`;
  setActive(Math.min(active, Math.max(0, opts.length - 1)));
}

function setActive(i, scroll = true) {
  active = i;
  for (const li of $$("[role=option]", list)) li.setAttribute("aria-selected", String(Number(li.dataset.i) === i));
  const on = $(`#pal-${i}`, list);
  if (on) { input.setAttribute("aria-activedescendant", on.id); if (scroll) on.scrollIntoView({ block: "nearest" }); }
  else input.removeAttribute("aria-activedescendant");
}

function onKey(e) {
  e.stopPropagation();
  if (e.key === "Escape") { e.preventDefault(); close(); }
  else if (e.key === "ArrowDown") { e.preventDefault(); if (opts.length) setActive((active + 1) % opts.length); }
  else if (e.key === "ArrowUp") { e.preventDefault(); if (opts.length) setActive((active - 1 + opts.length) % opts.length); }
  else if (e.key === "Enter") { e.preventDefault(); choose(active); }
  else if (e.key === "k" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); close(); }
}

function choose(i) {
  const o = opts[i];
  if (!o) return;
  close(false);
  o.run();
}

export const isOpen = () => !!el && !el.hidden;

/* open(goToReference): the callback opens a reference by id */
export function open(goToReference) {
  go = goToReference;
  if (!el) build();
  if (!el.hidden) return;
  back = document.activeElement;
  el.hidden = false;
  input.value = "";
  active = 0;
  refsCache = [];
  paint(refsCache);
  search();
  input.focus();
}

export function close(restore = true) {
  if (!el || el.hidden) return;
  el.hidden = true;
  clearTimeout(timer);
  if (restore && back && back.isConnected && back !== document.body) back.focus({ preventScroll: true });
  back = null;
}
