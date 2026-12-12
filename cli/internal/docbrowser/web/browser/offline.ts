import { CopyStorageError } from '../src/browse/db/storage';

const prefix = 'ddx-document-browser-';

function installed(worker: ServiceWorker) {
	return new Promise<void>((resolve, reject) => {
		const check = () => {
			switch (worker.state) {
				case 'activated':
					worker.removeEventListener('statechange', check);
					resolve();
					break;
				case 'redundant':
					worker.removeEventListener('statechange', check);
					reject(new Error('The offline page could not be installed'));
					break;
			}
		};
		worker.addEventListener('statechange', check);
		check();
	});
}

export async function hasOfflineCache() {
	return (
		typeof caches !== 'undefined' && (await caches.keys()).some((key) => key.startsWith(prefix))
	);
}

function ensureShell(worker: ServiceWorker) {
	return new Promise<void>((resolve, reject) => {
		const { port1, port2 } = new MessageChannel();
		const finish = (ready: boolean) => {
			clearTimeout(timer);
			port1.close();
			if (ready) resolve();
			else reject(new Error('The offline page is incomplete'));
		};
		const timer = setTimeout(() => finish(false), 22_000);
		port1.onmessage = (event) => finish(event.data === true);
		try {
			worker.postMessage('ensure-shell', [port2]);
		} catch {
			port2.close();
			finish(false);
		}
	});
}

export async function enableOffline() {
	try {
		const existing = await navigator.serviceWorker.getRegistration('/');
		const registration =
			existing ??
			(await navigator.serviceWorker.register('/offline-worker.js', { updateViaCache: 'none' }));
		const worker = registration.installing ?? registration.waiting ?? registration.active;
		if (!worker) throw new Error('No offline page worker');
		await installed(worker);
		await ensureShell(worker);
	} catch (err) {
		throw new CopyStorageError(
			'Could not save the offline page. Check that ddx is running and the browser has space for site data.',
			{ cause: err }
		);
	}
}

export async function clearOffline() {
	const registration = await navigator.serviceWorker.getRegistration('/');
	const worker = registration?.installing ?? registration?.waiting ?? registration?.active;
	if (worker && new URL(worker.scriptURL).pathname === '/offline-worker.js') {
		// Let an in-flight install finish or fail before deleting its cache.
		if (registration?.installing) await installed(registration.installing).catch(() => {});
		await registration?.unregister();
	}
	for (const key of await caches.keys()) {
		if (key.startsWith(prefix)) await caches.delete(key);
	}
}
