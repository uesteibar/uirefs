// uirefs demo controller, injected inline by GET /demo/<id> before the demo's own scripts (docs/v2.md section 8).
// It scales the demo's clock so the UI can play it slower or pause it. Parent -> demo: {uirefs:"rate",value},
// {uirefs:"pause"}, {uirefs:"play"}; demo -> parent: {uirefs:"ready"}. At rate 1 it changes nothing.
(() => {
  const W = window, D = document, P = W.performance, R = [.25, .5, 1, 2];
  const pn = P.now.bind(P), dn = Date.now, nRAF = W.requestAnimationFrame.bind(W), nCAF = W.cancelAnimationFrame.bind(W);
  const nST = W.setTimeout.bind(W), nCT = W.clearTimeout.bind(W);
  let want = 1, paused = false, rate = 1, r0 = 0, v0 = 0, d0 = 0, moved = false, loop = false;
  const toV = t => v0 + (t - r0) * rate, now = () => toV(pn());

  P.now = now;
  Date.now = () => moved ? Math.floor(d0 + now()) : dn();

  // requestAnimationFrame: scaled timestamps; while paused the callbacks wait.
  let rid = 0, held = [];
  const rm = new Map();
  W.requestAnimationFrame = cb => {
    const id = ++rid;
    const run = ts => { if (!rate) { held.push([id, run]); return; } rm.delete(id); cb(toV(ts)); };
    rm.set(id, nRAF(run));
    return id;
  };
  W.cancelAnimationFrame = id => { nCAF(rm.get(id)); rm.delete(id); held = held.filter(h => h[0] !== id); };

  // Timers: delays run on the scaled clock and are re-armed when the rate changes.
  let tid = 0;
  const T = new Map();
  const arm = (id, t) => { nCT(t.n); t.n = 0; if (rate) { t.at = pn(); t.n = nST(fire, t.left / rate, id); } };
  const fire = id => {
    const t = T.get(id);
    if (!t) return;
    if (t.iv) { t.left = t.d; arm(id, t); } else T.delete(id);
    typeof t.f === "function" ? t.f(...t.a) : (0, eval)(String(t.f));
  };
  const add = iv => (f, d, ...a) => { d = Math.max(0, +d || 0); const id = ++tid; const t = { f, a, d, left: d, iv }; T.set(id, t); arm(id, t); return id; };
  const clear = id => { const t = T.get(id); if (t) { nCT(t.n); T.delete(id); } };
  W.setTimeout = add(false); W.setInterval = add(true);
  W.clearTimeout = W.clearInterval = clear;

  // Web Animations (CSS animations, transitions, element.animate) and media.
  const own = new WeakMap(), media = new WeakMap();
  const track = a => { if (!own.has(a)) own.set(a, a.playbackRate); a.playbackRate = own.get(a) * rate; };
  const sweep = all => {
    if (D.getAnimations) for (const a of D.getAnimations()) if (all || !own.has(a)) track(a);
    for (const m of D.querySelectorAll("video,audio")) {
      if (rate) { if (m.playbackRate !== rate) m.playbackRate = rate; if (media.get(m)) { media.delete(m); m.play().catch(() => {}); } }
      else if (!m.paused) { media.set(m, 1); m.pause(); }
    }
  };
  const tick = () => { sweep(); if (rate !== 1) nRAF(tick); else loop = false; };
  const nAnimate = Element.prototype.animate;
  if (nAnimate) Element.prototype.animate = function (...a) { const x = nAnimate.apply(this, a); if (rate !== 1) track(x); return x; };
  for (const e of ["transitionrun", "animationstart", "play"]) D.addEventListener(e, () => { if (moved) sweep(); }, true);

  const set = () => {
    const next = paused ? 0 : want;
    if (next === rate) return;
    if (!moved) { moved = true; d0 = dn() - pn(); }
    const t = pn();
    for (const x of T.values()) if (x.n) x.left = Math.max(0, x.left - (t - x.at) * rate);
    v0 = toV(t); r0 = t; rate = next;
    for (const [id, x] of T) arm(id, x);
    if (rate) { const h = held; held = []; for (const [id, run] of h) rm.set(id, nRAF(run)); }
    sweep(true);
    if (rate !== 1 && !loop) { loop = true; nRAF(tick); }
  };

  W.addEventListener("message", e => {
    const m = e.data;
    if (e.source !== W.parent || !m || typeof m.uirefs !== "string") return;
    if (m.uirefs === "rate" && R.includes(m.value)) want = m.value;
    else if (m.uirefs === "pause") paused = true;
    else if (m.uirefs === "play") paused = false;
    else return;
    set();
  });
  if (W.parent !== W) W.parent.postMessage({ uirefs: "ready" }, "*");
})();
