/* Static manifest is injected by the production build. No runtime response caching. */
const BUILD = '__CRATEDESK_BUILD__';
const ASSETS = []; // __CRATEDESK_ASSETS__
const PREFIX = 'cratedesk-shell-';
const CACHE = PREFIX + BUILD;
const NAVIGATION_TIMEOUT_MS = 4000;
const allowed = new Set(ASSETS);

self.addEventListener('install', event => {
  event.waitUntil((async () => {
    if (!ASSETS.includes('/index.html')) throw new Error('Production shell manifest missing');
    const cache = await caches.open(CACHE);
    try {
      await Promise.all(ASSETS.map(async path => {
        const response = await fetch(path, { cache: 'reload', credentials: 'omit' });
        if (!response.ok || response.redirected || response.type === 'opaque') throw new Error('Incomplete static shell');
        const type = response.headers.get('Content-Type') || '';
        if (path.endsWith('.js') && !/(javascript|ecmascript)/i.test(type) || path.endsWith('.css') && !type.includes('text/css') || path === '/index.html' && !type.includes('text/html')) throw new Error('Invalid static asset type');
        await cache.put(path, response);
      }));
    } catch (error) { await caches.delete(CACHE); throw error; }
    // No unconditional skipWaiting: open pages keep the chunks that match them.
  })());
});

// A freshly started page that already runs this build may take it over, if no other tab still needs the old one.
self.addEventListener('message', event => {
  if (!event.data || event.data.type !== 'CRATEDESK_SHELL_STARTED' || !allowed.has(event.data.entry)) return;
  event.waitUntil((async () => {
    const pages = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
    if (pages.length <= 1) await self.skipWaiting();
  })());
});

self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    const names = await caches.keys();
    await Promise.all(names.filter(name => name.startsWith(PREFIX) && name !== CACHE || name === 'cratedesk-v1').map(name => caches.delete(name)));
    await self.clients.claim();
  })());
});

const cachedAsset = async path => (await caches.open(CACHE)).match(path);

// Online the server decides which version starts; the stored shell only covers dead or failing connections.
async function openPage(request) {
  const stored = await cachedAsset('/index.html');
  if (!stored) return fetch(request);
  let timer;
  const timeout = new Promise(resolve => { timer = self.setTimeout(() => resolve(null), NAVIGATION_TIMEOUT_MS); });
  const response = await Promise.race([fetch(request).catch(() => null), timeout]);
  self.clearTimeout(timer);
  return response && response.status < 500 ? response : stored;
}

self.addEventListener('fetch', event => {
  const request = event.request, url = new self.URL(request.url);
  // Never touch API, auth, photos or other user responses.
  if (request.method !== 'GET' || url.origin !== self.location.origin || url.pathname === '/api' || url.pathname.startsWith('/api/') || request.headers.has('Authorization')) return;
  if (request.mode === 'navigate') {
    if (!url.pathname.startsWith('/scanner-app/')) event.respondWith(openPage(request));
    return;
  }
  if (url.search || !allowed.has(url.pathname)) return;
  event.respondWith((async () => await cachedAsset(url.pathname) || fetch(request))());
});
