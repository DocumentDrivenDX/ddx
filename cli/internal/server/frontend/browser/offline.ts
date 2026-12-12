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

export async function enableOffline() {
	try {
		const registration = await navigator.serviceWorker.register('/offline-worker.js', {
			updateViaCache: 'none'
		});
		const worker = registration.active ?? registration.installing ?? registration.waiting;
		if (!worker) throw new Error('No offline page worker');
		await installed(worker);
	} catch (err) {
		throw new CopyStorageError(
			'Could not save the offline page. Check the browser’s site storage settings and try again.',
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
