const CACHE_NAME = 'alcove-shell-v232';
const SHELL = [
  '/', '/app.css?v=pkg232', '/app.js?v=pkg232', '/desktop.js?v=pkg232', '/docker.js?v=pkg232',
  '/files.js?v=pkg232', '/remote.js?v=pkg232', '/settings.js?v=pkg232', '/store.js?v=pkg232',
  '/cloud.js?v=pkg232', '/state.js?v=pkg232', '/icons.js?v=pkg232', '/discovery.js?v=pkg232',
  '/compose-check.js?v=pkg232', '/users.js?v=pkg232', '/maintenance.js?v=pkg232', '/i18n-extra.js?v=pkg232', '/localize.js?v=pkg232', '/avatar-utils.js?v=pkg232', '/stack-view.js?v=pkg232', '/security.js?v=pkg232', '/updates.js?v=pkg232', '/qr.js?v=pkg232', '/vnc-touch.js?v=pkg232',
  '/terminal-standalone.html', '/terminal-standalone.js?v=pkg232', '/vnc-standalone.html', '/vnc-standalone.js?v=pkg232', '/alcove.svg',
  '/alcove-180.png', '/alcove-192.png', '/alcove-512.png', '/alcove-maskable-192.png', '/alcove-maskable-512.png',
  '/favicon.ico', '/manifest.webmanifest?v=4',
  '/vendor/xterm/xterm.css', '/vendor/xterm/xterm.js', '/vendor/xterm/addon-fit.js',
  '/fonts/term-regular.woff2', '/fonts/term-bold.woff2',
];

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(CACHE_NAME).then((cache) => cache.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (event) => {
  event.waitUntil(caches.keys().then((keys) => Promise.all(keys.filter((key) => key !== CACHE_NAME).map((key) => caches.delete(key)))).then(() => self.clients.claim()));
});

self.addEventListener('fetch', (event) => {
  const request = event.request;
  const url = new URL(request.url);
  if (request.method !== 'GET' || url.origin !== self.location.origin || url.pathname.startsWith('/api/') || url.pathname.startsWith('/s/')) return;
  if (url.pathname === '/' || /\.(?:css|js|svg|webmanifest|woff2)$/.test(url.pathname)) {
    event.respondWith(fetch(request).then((response) => {
      if (response.ok && response.type === 'basic') {
        const copy = response.clone();
        caches.open(CACHE_NAME).then((cache) => cache.put(request, copy));
      }
      return response;
    }).catch(async () => (await caches.match(request)) || (url.pathname === '/' ? caches.match('/') : Response.error())));
  }
});
