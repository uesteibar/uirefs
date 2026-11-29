// uirefs service worker: network only, no caching (docs/v2.md section 7).
// It exists so Chrome on Android offers "Install app" and the share target.
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", e => e.waitUntil(self.clients.claim()));
self.addEventListener("fetch", () => {});
