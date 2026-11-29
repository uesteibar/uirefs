/* Full-page views: the inbox (#/inbox), capture setup (#/setup) and the share page (/share). */
import { $, esc, api, hostOf, relTime, toast, codeRow, killHTML, onKill, firstURL, normURL, ICON } from "./util.js";

const refLink = r => `<a class="rlink" href="/#/r/${encodeURIComponent(r.id)}">${esc(r.title || r.id)}</a>`;
const urlLine = url => {
  const h = hostOf(url);
  let rest = "";
  try { const u = new URL(url); rest = (u.pathname === "/" ? "" : u.pathname) + u.search; } catch { rest = ""; }
  return `<a class="iurl" href="${esc(url)}" target="_blank" rel="noopener" title="${esc(url)}"><b>${esc(h || url)}</b><span>${esc(rest)}</span></a>`;
};

/* ---------- inbox dot in the top bar ---------- */
export async function refreshDot() {
  try {
    const body = await api("GET", "/api/inbox?status=needs_input");
    $(".ibx").classList.toggle("on", (body.items || []).length > 0);
  } catch { /* the dot is a hint; the inbox view shows errors */ }
}

/* ---------- inbox ---------- */
const GROUPS = [
  ["Needs your answer", it => it.status === "needs_input"],
  ["Queued", it => it.status === "pending" || it.status === "processing"],
  ["Failed", it => it.status === "failed"],
  ["Done", it => it.status === "done"],
];
const DONE_SHOWN = 20;
const STATUS_LABEL = { pending: "Queued", processing: "Processing", needs_input: "Needs answer", done: "Done", failed: "Failed" };

function itemHTML(it) {
  let body = "";
  if (it.note) body += `<p class="inote">${esc(it.note)}</p>`;
  if (it.status === "needs_input") {
    body += `<p class="iq">${esc(it.question || "The agent has a question.")}</p>
      <form class="ians" data-answer="${esc(it.id)}"><input name="answer" required placeholder="Your answer" aria-label="Answer to: ${esc(it.question || "")}" autocomplete="off">
      <button type="submit" class="pri">Send</button></form>`;
  }
  if (it.answer && it.status !== "needs_input") body += `<p class="imsg">You answered: ${esc(it.answer)}</p>`;
  if (it.message && (it.status === "failed" || it.status === "done")) body += `<p class="imsg${it.status === "failed" ? " bad" : ""}">${esc(it.message)}</p>`;
  const known = new Map((it.existing_refs || []).map(r => [r.id, r]));
  if (it.status === "done" && (it.ref_ids || []).length) body += `<p class="irefs">Saved as ${it.ref_ids.map(id => refLink(known.get(id) || { id })).join(", ")}</p>`;
  else if (known.size && it.status !== "done") body += `<p class="irefs">Already saved: ${[...known.values()].map(refLink).join(", ")}</p>`;
  const acts = [];
  if (it.status === "failed") acts.push(`<button type="button" class="tbtn" data-retry="${esc(it.id)}">${ICON.replay}<span>Retry</span></button>`);
  if (it.status !== "processing") acts.push(`<button type="button" class="tbtn" data-dismiss="${esc(it.id)}">Dismiss</button>`);
  acts.push(killHTML(it.id));
  return `<li class="iitem" data-id="${esc(it.id)}" data-status="${esc(it.status)}">
    <div class="ihead">${urlLine(it.url)}<span class="istat s-${esc(it.status)}">${esc(STATUS_LABEL[it.status] || it.status)}</span>
      <time datetime="${esc(it.created_at)}" title="${esc(new Date(it.created_at).toLocaleString())}">${esc(relTime(it.created_at))}</time></div>
    ${body}<div class="iacts">${acts.join("")}</div></li>`;
}

let inboxTimer = 0, inboxRoot = null;
export function stopInbox() { clearInterval(inboxTimer); inboxTimer = 0; inboxRoot = null; }

export async function renderInbox(root) {
  if (inboxRoot !== root) {
    stopInbox();
    inboxRoot = root;
    root.innerHTML = `<div class="phead"><h1>Inbox</h1><a class="tbtn" href="#/setup">Capture setup</a></div>
      <p class="plead">Links you send from your phone, browser or an agent chat wait here until an agent saves them. Ask an agent to “process my uirefs inbox”.</p>
      <div class="ibody" aria-live="polite"><div class="wait short"></div></div>`;
    root.onclick = onInboxClick;
    root.onsubmit = onInboxSubmit;
    inboxTimer = setInterval(() => { if (!document.hidden && !root.contains(document.activeElement)) paintInbox(root); }, 15000);
  }
  await paintInbox(root);
}

async function paintInbox(root) {
  const box = $(".ibody", root);
  let body;
  try { body = await api("GET", "/api/inbox"); }
  catch (err) { box.innerHTML = `<p class="nope">Could not load the inbox. ${esc(err.message)}</p>`; return; }
  if (inboxRoot !== root) return;
  const items = body.items || [];
  $(".ibx").classList.toggle("on", items.some(it => it.status === "needs_input"));
  if (!items.length) {
    box.innerHTML = `<div class="pempty"><p>Nothing waiting.</p><a class="tbtn" href="#/setup">Set up capture from your phone and browser</a></div>`;
    return;
  }
  box.innerHTML = GROUPS.map(([title, test]) => {
    let rows = items.filter(test);
    if (title === "Done") rows = rows.slice(0, DONE_SHOWN);
    return rows.length ? `<section class="igroup"><h2>${title}<span>${rows.length}</span></h2><ul>${rows.map(itemHTML).join("")}</ul></section>` : "";
  }).join("");
}

async function act(root, fn, done) {
  try { await fn(); if (done) toast(done); }
  catch (err) { toast(err.message || "That did not work."); }
  await paintInbox(root);
}

function onInboxClick(e) {
  const root = e.currentTarget;
  if (onKill(e, id => act(root, () => api("DELETE", "/api/inbox/" + encodeURIComponent(id)), "Deleted"))) return;
  const r = e.target.closest("[data-retry]");
  if (r) { act(root, () => api("PATCH", "/api/inbox/" + encodeURIComponent(r.dataset.retry), { status: "pending" }), "Queued again"); return; }
  const d = e.target.closest("[data-dismiss]");
  if (d) act(root, () => api("PATCH", "/api/inbox/" + encodeURIComponent(d.dataset.dismiss), { status: "dismissed" }), "Dismissed");
}

function onInboxSubmit(e) {
  const f = e.target.closest("[data-answer]");
  if (!f) return;
  e.preventDefault();
  const answer = f.answer.value.trim();
  if (!answer) { f.answer.focus(); return; }
  act(e.currentTarget, () => api("PATCH", "/api/inbox/" + encodeURIComponent(f.dataset.answer), { answer }), "Answer sent");
}

/* ---------- capture setup ---------- */
export const bookmarklet = origin =>
  `javascript:window.open('${origin}/share?url='+encodeURIComponent(location.href)+'&title='+encodeURIComponent(document.title),'uirefs','width=420,height=560')`;

export function renderSetup(root) {
  stopInbox();
  const o = location.origin, process = "Process my uirefs inbox";
  const insecure = !window.isSecureContext;
  root.innerHTML = `<div class="phead"><h1>Capture setup</h1><a class="tbtn" href="#/inbox">Open inbox</a></div>
  <p class="plead">Send links to the inbox from anywhere. An agent turns them into references later.</p>
  <div class="steps">
    <section class="sec"><h2>Android</h2><ol>
      <li>Open <b>${esc(o)}</b> in Chrome.</li>
      <li>Menu <b>⋮</b> → <b>Install app</b>.</li>
      <li>In any app: <b>Share</b> → <b>uirefs</b>, then <b>Save</b>.</li></ol>
      ${insecure ? `<p class="hint">Chrome offers Install app only over HTTPS or on localhost. On a plain http address, use the bookmarklet or the iPhone steps with Chrome’s share menu instead.</p>` : ""}
    </section>
    <section class="sec"><h2>iPhone</h2><ol>
      <li>Open <b>Shortcuts</b>, tap <b>+</b>, name it <b>Save to uirefs</b>.</li>
      <li>Tap <b>ⓘ</b>, turn on <b>Show in Share Sheet</b>. The first action becomes <b>Receive URLs from Share Sheet</b>.</li>
      <li>Add <b>URL Encode</b> with <b>Shortcut Input</b>.</li>
      <li>Add <b>Open URLs</b>. Paste this, then add the <b>URL Encoded Text</b> variable right after it:${codeRow(o + "/share?url=")}</li>
      <li>In Safari or any app: <b>Share</b> → <b>Save to uirefs</b>.</li></ol>
    </section>
    <section class="sec"><h2>Desktop browser</h2><ol>
      <li>Drag this to your bookmarks bar: <a class="bml" href="${esc(bookmarklet(o))}" data-bml>Save to uirefs</a></li>
      <li>On any page, click it. A small window opens; press <b>Save</b>.</li></ol>
      <p class="hint">Or create a bookmark by hand with this address:</p>${codeRow(bookmarklet(o))}
    </section>
    <section class="sec"><h2>Any agent chat</h2><p>With the uirefs MCP connected, write:</p>
      ${codeRow("Save https://example.com/page to uirefs")}${codeRow("Add https://example.com/page to the uirefs inbox")}
    </section>
    <section class="sec"><h2>Process the inbox</h2><p>Ask an agent:</p>${codeRow(process)}
      <p>Or run it on a schedule, for example every 30 minutes with cron:</p>
      ${codeRow(`claude -p "${process}" --allowedTools "mcp__uirefs,WebFetch"`)}${codeRow(`*/30 * * * * claude -p "${process}" --allowedTools "mcp__uirefs,WebFetch"`)}
    </section>
    <section class="sec"><h2>MCP</h2><p>Streamable HTTP, no auth:</p>${codeRow(o + "/mcp")}
      ${codeRow(`claude mcp add --transport http uirefs ${o}/mcp`)}
    </section>
  </div>`;
  root.onclick = e => {
    // running the bookmarklet here would only open this same page: it is meant to be dragged
    if (e.target.closest("[data-bml]")) { e.preventDefault(); toast("Drag it to the bookmarks bar."); }
  };
  root.onsubmit = null;
}

/* ---------- share page (/share): never writes on GET ---------- */
async function savedRefs(url) {
  const want = normURL(url), found = [];
  for (let offset = 0; offset < 5000; offset += 200) {
    const body = await api("GET", `/api/references?limit=200&offset=${offset}`);
    for (const r of body.items || []) if (r.source && r.source.url && normURL(r.source.url) === want) found.push(r);
    if ((body.items || []).length < 200) break;
  }
  return found;
}

export function renderShare(root) {
  const p = new URLSearchParams(location.search);
  const url = firstURL(p.get("url")) || firstURL(p.get("text")) || firstURL(p.get("title"));
  const title = (p.get("title") || "").trim();
  root.innerHTML = `<form class="share" novalidate>
    <a class="brand" href="/" aria-label="uirefs"><span class="mark" aria-hidden="true"><i></i><i></i><i></i><i></i></span><span class="word">uirefs</span></a>
    <h1>Save to inbox</h1>
    ${title && title !== url ? `<p class="stitle">${esc(title)}</p>` : ""}
    <label class="fld"><span>Link</span><input name="url" type="url" required value="${esc(url)}" placeholder="https://…" autocomplete="off" spellcheck="false"></label>
    <p class="sknown" hidden></p>
    <label class="fld"><span>Note <i>optional</i></span><textarea name="note" rows="3" placeholder="What caught your eye"></textarea></label>
    <p class="serr" role="alert" hidden></p>
    <div class="eact"><button type="submit" class="pri">Save to inbox</button></div>
  </form>`;
  const f = $("form", root), known = $(".sknown", root), errEl = $(".serr", root);
  let check = 0;
  const lookup = async () => {
    const mine = ++check, u = f.url.value.trim();
    known.hidden = true;
    if (!/^https?:\/\//i.test(u)) return;
    try {
      const refs = await savedRefs(u);
      if (mine !== check || !refs.length) return;
      known.innerHTML = `Already saved as ${refs.map(r => `<a href="/#/r/${encodeURIComponent(r.id)}" target="_blank" rel="noopener">${esc(r.title)}</a>`).join(", ")}. You can still save it again.`;
      known.hidden = false;
    } catch { /* the check is a courtesy */ }
  };
  let t = 0;
  f.url.addEventListener("input", () => { clearTimeout(t); t = setTimeout(lookup, 300); });
  lookup();
  f.addEventListener("keydown", e => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); f.requestSubmit(); } });
  f.addEventListener("submit", async e => {
    e.preventDefault();
    const u = f.url.value.trim();
    errEl.hidden = true;
    if (!/^https?:\/\/\S+$/i.test(u)) { errEl.textContent = "Enter an http or https link."; errEl.hidden = false; f.url.focus(); return; }
    const btn = $(".pri", f);
    btn.disabled = true;
    try {
      await api("POST", "/api/inbox", { url: u, note: f.note.value.trim() });
    } catch (err) {
      btn.disabled = false;
      errEl.textContent = `Not saved. ${err.message || ""}`.trim();
      errEl.hidden = false;
      return;
    }
    const popup = !!window.opener;
    root.innerHTML = `<div class="share done" role="status"><span class="okmark">${ICON.check}</span><h1>Saved to inbox</h1>
      <p class="stitle">${esc(hostOf(u))}</p>${popup ? `<p class="hint">This window closes by itself.</p>` : `<a class="tbtn" href="/#/inbox">Open inbox</a>`}</div>`;
    if (popup) setTimeout(() => window.close(), 1200);
  });
  if (url) f.note.focus({ preventScroll: true }); else f.url.focus({ preventScroll: true });
}

