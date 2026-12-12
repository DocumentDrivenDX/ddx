// Replaced at build time with this version's assets.
const shell = [];
const version = '';
const prefix = 'ddx-document-browser-';
const cacheName = prefix + version;

let filling;
function ensureShell() {
	filling ??= (async () => {
		const cache = await caches.open(cacheName);
		const cached = new Set((await cache.keys()).map((request) => new URL(request.url).pathname));
		const missing = shell.filter((path) => !cached.has(path));
		const deadline = AbortSignal.timeout(20_000);
		const files = await Promise.all(
			missing.map(async (path) => {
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
	})()
		.catch(async (err) => {
			await caches.delete(cacheName);
			throw err;
		})
		.finally(() => {
			filling = undefined;
		});
	return filling;
}

self.addEventListener('install', (event) => {
	event.waitUntil(ensureShell().then(() => self.skipWaiting()));
});

self.addEventListener('message', (event) => {
	if (event.data !== 'ensure-shell' || !event.ports[0]) return;
	const reply = event.ports[0];
	event.waitUntil(
		ensureShell().then(
			() => reply.postMessage(true),
			() => reply.postMessage(false)
		)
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
