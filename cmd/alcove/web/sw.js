const CACHE_NAME = 'alcove-shell-v220';
const SHELL = [
  '/', '/app.css?v=pkg220', '/app.js?v=pkg220', '/desktop.js?v=pkg220', '/docker.js?v=pkg220',
  '/files.js?v=pkg220', '/remote.js?v=pkg220', '/settings.js?v=pkg220', '/store.js?v=pkg220',
  '/cloud.js?v=pkg220', '/state.js?v=pkg220', '/icons.js?v=pkg220', '/discovery.js?v=pkg220',
  '/compose-check.js?v=pkg220', '/users.js?v=pkg220', '/maintenance.js?v=pkg220', '/i18n-extra.js?v=pkg220', '/localize.js?v=pkg220', '/avatar-utils.js?v=pkg220', '/stack-view.js?v=pkg220', '/security.js?v=pkg220', '/updates.js?v=pkg220', '/qr.js?v=pkg220', '/vnc-touch.js?v=pkg220',
  '/terminal-standalone.html', '/terminal-standalone.js?v=pkg220', '/vnc-standalone.html', '/vnc-standalone.js?v=pkg220', '/alcove.svg',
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
