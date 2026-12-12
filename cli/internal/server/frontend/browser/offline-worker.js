// Replaced at build time with this version's assets.
const shell = [];
const version = '';
const prefix = 'ddx-document-browser-';
const cacheName = prefix + version;

self.addEventListener('install', (event) => {
	event.waitUntil(
		(async () => {
			try {
				const cache = await caches.open(cacheName);
				const deadline = AbortSignal.timeout(20_000);
				const files = await Promise.all(
					shell.map(async (path) => {
						const request = new Request(new URL(path, self.location.origin), {
							cache: 'reload',
							credentials: 'omit',
							redirect: 'error',
							signal: deadline
						});
						const response = await fetch(request);
						if (!response.ok) throw new Error('Could not cache the document browser');
						return [request, response];
					})
				);
				await Promise.all(files.map(([request, response]) => cache.put(request, response)));
				await self.skipWaiting();
			} catch (err) {
				await caches.delete(cacheName);
				throw err;
			}
		})()
	);
});

self.addEventListener('activate', (event) => {
	event.waitUntil(
		(async () => {
			for (const key of await caches.keys()) {
				if (key.startsWith(prefix) && key !== cacheName) await caches.delete(key);
			}
			await self.clients.claim();
		})()
	);
});

self.addEventListener('fetch', (event) => {
	const request = event.request;
	if (request.method !== 'GET') return;
	const url = new URL(request.url);
	if (url.origin !== self.location.origin || !shell.includes(url.pathname)) return;
	// Only serve the app shell and static build artifacts. Credential and
	// document requests always go straight to ddx.
	event.respondWith(
		(async () => {
			const cached = await caches.match(url.pathname, { cacheName });
			return cached ?? fetch(request);
		})()
	);
});
