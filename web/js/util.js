/* Small helpers shared by the views. */

export const $ = (s, el = document) => el.querySelector(s);
export const $$ = (s, el = document) => [...el.querySelectorAll(s)];
export const esc = s => String(s ?? "").replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
export const calm = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
export const phone = () => matchMedia("(max-width: 760px)").matches;
export const hostOf = url => { try { return new URL(url).hostname.replace(/^www\./, ""); } catch { return ""; } };

export const ICON = {
  x: `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="m6 6 8 8M14 6l-8 8"/></svg>`,
  out: `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M7 13 13 7M8 7h5v5"/></svg>`,
  expand: `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M4 8V4h4M16 12v4h-4M4 4l4.5 4.5M16 16l-4.5-4.5"/></svg>`,
  shrink: `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M8.5 4v4.5H4M11.5 16v-4.5H16M8.5 8.5 4 4M11.5 11.5 16 16"/></svg>`,
  link: `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M8.5 11.5a3.5 3.5 0 0 0 5 0l2-2a3.5 3.5 0 0 0-5-5l-1 1M11.5 8.5a3.5 3.5 0 0 0-5 0l-2 2a3.5 3.5 0 0 0 5 5l1-1"/></svg>`,
  replay: `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M4.5 10a5.5 5.5 0 1 0 1.7-4"/><path d="M5.5 3v3.5H9"/></svg>`,
  pause: `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M7.5 5.5v9M12.5 5.5v9"/></svg>`,
  play: `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M7 5.2v9.6l7.5-4.8z"/></svg>`,
  copy: `<svg viewBox="0 0 20 20" aria-hidden="true"><rect x="7" y="7" width="9" height="9" rx="2"/><path d="M13 7V5.5A1.5 1.5 0 0 0 11.5 4h-6A1.5 1.5 0 0 0 4 5.5v6A1.5 1.5 0 0 0 5.5 13H7"/></svg>`,
  check: `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="m5 10.5 3.2 3L15 6.5"/></svg>`,
  edit: `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M12.5 4.5 15.5 7.5 7.5 15.5H4.5V12.5z"/></svg>`,
};
export const TYPE_LABEL = { component: "Component", site: "Site", animation: "Animation", identity: "Identity", resource: "Resource" };

/* JSON API call. Throws an Error with the service's message on a non-2xx answer. */
export async function api(method, path, body) {
  const init = { method, cache: "no-store" };
  if (body !== undefined) { init.headers = { "Content-Type": "application/json" }; init.body = JSON.stringify(body); }
  const r = await fetch(path, init);
  if (!r.ok) {
    let msg = "";
    try { msg = ((await r.json()) || {}).error || ""; } catch { /* no json body */ }
    const err = new Error(msg || `The service answered ${r.status}.`);
    err.status = r.status;
    throw err;
  }
  return r.status === 204 ? null : r.json();
}

/* First http(s) URL in a string, or "". */
export const firstURL = s => (String(s || "").match(/https?:\/\/[^\s<>"']+/i) || [""])[0].replace(/[),.;:!?]+$/, "");
export const isURL = s => {
  const t = String(s || "").trim();
  if (/\s/.test(t)) return false;
  try { const u = new URL(t); return /^https?:$/.test(u.protocol) && !!u.hostname; } catch { return false; }
};

/* Same rules as the service (docs/v2.md section 3), so the UI can say "already saved" before saving. */
export function normURL(raw) {
  let u;
  try { u = new URL(raw); } catch { return String(raw || ""); }
  let host = u.hostname.toLowerCase().replace(/^www\./, "");
  if (["twitter.com", "mobile.twitter.com", "fxtwitter.com", "vxtwitter.com", "fixupx.com"].includes(host)) host = "x.com";
  const q = new URLSearchParams(u.search);
  for (const k of [...q.keys()]) if (host === "x.com" || /^utm_/.test(k) || ["ref", "ref_src", "s", "t", "fbclid", "gclid"].includes(k)) q.delete(k);
  let p = u.pathname;
  if (p.length > 1) p = p.replace(/\/+$/, "");
  const qs = q.toString();
  return `${u.protocol.toLowerCase()}//${host}${u.port ? ":" + u.port : ""}${p}${qs ? "?" + qs : ""}`;
}

export function relTime(iso) {
  const t = new Date(iso);
  if (isNaN(t)) return "";
  const s = (Date.now() - t) / 1000;
  if (s < 60) return "Just now";
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  if (s < 86400 * 7) return `${Math.floor(s / 86400)} d ago`;
  return t.toLocaleDateString(undefined, { day: "numeric", month: "short" });
}

/* copy with a fallback for non-secure contexts (plain http on the private network) */
export async function copyText(text) {
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch { /* fall through to execCommand */ }
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.setAttribute("readonly", "");
  ta.style.cssText = "position:fixed;top:0;left:-9999px;opacity:0";
  document.body.append(ta);
  ta.select();
  ta.setSelectionRange(0, text.length);
  let ok = false;
  try { ok = document.execCommand("copy"); } catch { ok = false; }
  ta.remove();
  return ok;
}

let toastTimer = 0;
export function toast(msg) {
  const el = $(".toast");
  el.hidden = true;
  void el.offsetWidth;
  el.textContent = msg;
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, msg.length < 24 ? 2200 : 6000);
}

/* segmented control: the thumb slides to the pressed button */
export function placeThumb(seg, animate = true) {
  const on = $('button[aria-pressed="true"], button[aria-selected="true"]', seg), th = $(".thumb", seg);
  if (!on || !th) return;
  if (!animate) seg.classList.remove("ready");
  th.style.setProperty("--x", on.offsetLeft + "px");
  th.style.setProperty("--w", on.offsetWidth + "px");
  if (!animate) { th.getBoundingClientRect(); requestAnimationFrame(() => seg.classList.add("ready")); }
}
export function press(seg, btn) {
  for (const b of $$("button", seg)) b.setAttribute("aria-pressed", String(b === btn));
  placeThumb(seg);
}

/* one-line code with a Copy button */
export const codeRow = (text, label = "Copy") =>
  `<div class="code"><code>${esc(text)}</code><button type="button" class="tbtn" data-copytext="${esc(text)}">${ICON.copy}<span>${esc(label)}</span></button></div>`;
document.addEventListener("click", async e => {
  const b = e.target.closest("[data-copytext]");
  if (!b) return;
  const ok = await copyText(b.dataset.copytext);
  const span = $("span", b), was = span.textContent;
  if (ok) { b.classList.add("done"); span.textContent = "Copied"; setTimeout(() => { b.classList.remove("done"); span.textContent = was; }, 1600); }
  else toast("Could not copy.");
});

/* delete: one pill that opens into Cancel / Delete; the second press runs the action */
export const killHTML = (id, label = "Delete") =>
  `<div class="kill" data-kill="${esc(id)}"><span class="no-w"><button type="button" class="no" tabindex="-1">Cancel</button></span><button type="button" class="yes">${esc(label)}</button></div>`;
let armed = null, armTimer = 0;
export const isArmed = () => !!armed;
export function disarm() {
  if (!armed) return;
  armed.classList.remove("arm", "shake");
  $(".no", armed).tabIndex = -1;
  armed = null;
  clearTimeout(armTimer);
}
function arm(k) {
  disarm();
  armed = k;
  k.classList.add("arm");
  $(".no", k).tabIndex = 0;
  clearTimeout(armTimer);
  armTimer = setTimeout(disarm, 5000);
}
/* Returns true when the click belonged to a delete pill; calls run(id) on the confirming press. */
export function onKill(e, run) {
  const k = e.target.closest("[data-kill]");
  if (!k) return false;
  e.preventDefault(); e.stopPropagation();
  if (e.target.closest(".no")) { disarm(); $(".yes", k).focus({ preventScroll: true }); return true; }
  if (!e.target.closest(".yes")) return true;
  if (k.classList.contains("arm")) { const id = k.dataset.kill; disarm(); run(id); }
  else arm(k);
  return true;
}
document.addEventListener("click", e => { if (armed && !armed.contains(e.target)) disarm(); });
