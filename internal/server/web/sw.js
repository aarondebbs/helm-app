// Helm service worker: keeps the app shell available offline. It never touches /api, /ws or downloads.
const CACHE = 'helm-shell-v87';
const SHELL = ['/', '/style.css', '/ui.css', '/festive.css', '/theme.js', '/app.js', '/extras.js', '/direct.js', '/device.js', '/modules.js', '/plans.js', '/control.js', '/pcs.js', '/pages.js', '/fixes.js', '/disk.js', '/home.js', '/seal.js', '/inbox.js', '/changelog.js', '/ops.js', '/store.js', '/palette.js', '/Inter.woff2', '/icon-192.png'];
self.addEventListener('install', e => { e.waitUntil(caches.open(CACHE).then(c => c.addAll(SHELL)).then(() => self.skipWaiting())); });
self.addEventListener('activate', e => { e.waitUntil(caches.keys().then(ks => Promise.all(ks.filter(k => k !== CACHE).map(k => caches.delete(k)))).then(() => self.clients.claim())); });
self.addEventListener('fetch', e => {
  const u = new URL(e.request.url);
  if (e.request.method !== 'GET' || u.origin !== location.origin || /^\/(api|ws|dl|healthz)/.test(u.pathname)) return;
  // network first so a new server version shows up immediately; the cache is only the offline fallback
  e.respondWith(fetch(e.request).then(r => { if (r.ok) { const c = r.clone(); caches.open(CACHE).then(x => x.put(e.request, c)); } return r; })
    .catch(() => caches.match(e.request).then(r => r || caches.match('/'))));
});

// Phone notifications (Web Push): show the alert, and open the console where it points when tapped.
self.addEventListener('push', e => {
  let d = {}; try { d = e.data ? e.data.json() : {}; } catch (x) { d = { title: 'Helm Cloud', body: e.data ? e.data.text() : '' }; }
  e.waitUntil(self.registration.showNotification(d.title || 'Helm Cloud', { body: d.body || '', icon: '/icon-192.png', badge: '/icon-192.png', tag: d.tag || 'helm', renotify: true, data: { url: d.url || '/#/alerts' } }));
});
self.addEventListener('notificationclick', e => {
  e.notification.close();
  const url = (e.notification.data && e.notification.data.url) || '/#/alerts';
  e.waitUntil(self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then(cs => {
    for (const c of cs) { if ('focus' in c) { c.navigate && c.navigate(url).catch(() => {}); return c.focus(); } }
    return self.clients.openWindow(url);
  }));
});
