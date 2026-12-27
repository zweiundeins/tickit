// tickit's service worker (FR-160.4, docs/architecture.md). The server
// puts VERSION, PRECACHE and OFFLINE in front of this file.
//
// It keeps the static files under their hashed, immutable names and the
// offline page, and handles nothing else but navigations, which go to the
// network and fall back to the offline page. Pages, actions, the stream,
// /api/ and /mcp never pass through it, so nothing with a person's data
// is ever stored.
const CACHE = 'tickit-' + VERSION

self.addEventListener('install', (e) => {
	e.waitUntil(caches.open(CACHE).then((c) => c.addAll([...PRECACHE, OFFLINE])).then(() => self.skipWaiting()))
})

self.addEventListener('activate', (e) => {
	e.waitUntil((async () => {
		for (const name of await caches.keys()) {
			if (name.startsWith('tickit-') && name !== CACHE) await caches.delete(name)
		}
		if (self.registration.navigationPreload) await self.registration.navigationPreload.enable()
		await self.clients.claim()
	})())
})

self.addEventListener('fetch', (e) => {
	const req = e.request
	if (req.method !== 'GET') return
	const url = new URL(req.url)
	if (url.origin !== location.origin) return
	if (req.mode === 'navigate') {
		e.respondWith(page(e))
	} else if (url.pathname.startsWith('/static/') && !req.headers.has('range')) {
		e.respondWith(asset(req))
	}
})

// page is a navigation from the network, or the offline page without one.
// A proxy's 502 or 504 means the same (FR-160.5); tickit's own 503 passes.
async function page(e) {
	try {
		const res = (await e.preloadResponse) || (await fetch(e.request))
		if (res.status !== 502 && res.status !== 504) return res
	} catch (err) {}
	return (await caches.match(OFFLINE, { cacheName: CACHE })) || Response.error()
}

// asset is a static file from the cache, else from the network, kept when
// the server marks it immutable: an old hashed name the server answers
// with the current file is not.
async function asset(req) {
	const cache = await caches.open(CACHE)
	const hit = await cache.match(req)
	if (hit) return hit
	const res = await fetch(req)
	if (res.status === 200 && /\bimmutable\b/.test(res.headers.get('Cache-Control') || '')) {
		cache.put(req, res.clone()).catch(() => {})
	}
	return res
}
