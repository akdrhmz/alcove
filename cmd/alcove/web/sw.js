const CACHE_NAME = 'alcove-shell-v224';
const SHELL = [
  '/', '/app.css?v=pkg224', '/app.js?v=pkg224', '/desktop.js?v=pkg224', '/docker.js?v=pkg224',
  '/files.js?v=pkg224', '/remote.js?v=pkg224', '/settings.js?v=pkg224', '/store.js?v=pkg224',
  '/cloud.js?v=pkg224', '/state.js?v=pkg224', '/icons.js?v=pkg224', '/discovery.js?v=pkg224',
  '/compose-check.js?v=pkg224', '/users.js?v=pkg224', '/maintenance.js?v=pkg224', '/i18n-extra.js?v=pkg224', '/localize.js?v=pkg224', '/avatar-utils.js?v=pkg224', '/stack-view.js?v=pkg224', '/security.js?v=pkg224', '/updates.js?v=pkg224', '/qr.js?v=pkg224', '/vnc-touch.js?v=pkg224',
  '/terminal-standalone.html', '/terminal-standalone.js?v=pkg224', '/vnc-standalone.html', '/vnc-standalone.js?v=pkg224', '/alcove.svg',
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
