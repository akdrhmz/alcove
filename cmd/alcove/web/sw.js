const CACHE_NAME = 'alcove-shell-v221';
const SHELL = [
  '/', '/app.css?v=pkg221', '/app.js?v=pkg221', '/desktop.js?v=pkg221', '/docker.js?v=pkg221',
  '/files.js?v=pkg221', '/remote.js?v=pkg221', '/settings.js?v=pkg221', '/store.js?v=pkg221',
  '/cloud.js?v=pkg221', '/state.js?v=pkg221', '/icons.js?v=pkg221', '/discovery.js?v=pkg221',
  '/compose-check.js?v=pkg221', '/users.js?v=pkg221', '/maintenance.js?v=pkg221', '/i18n-extra.js?v=pkg221', '/localize.js?v=pkg221', '/avatar-utils.js?v=pkg221', '/stack-view.js?v=pkg221', '/security.js?v=pkg221', '/updates.js?v=pkg221', '/qr.js?v=pkg221', '/vnc-touch.js?v=pkg221',
  '/terminal-standalone.html', '/terminal-standalone.js?v=pkg221', '/vnc-standalone.html', '/vnc-standalone.js?v=pkg221', '/alcove.svg',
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
