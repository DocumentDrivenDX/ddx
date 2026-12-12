export const copyDatabase = 'ddx-docs';
export const copyLock = 'ddx-copy';
export const copyChannel = 'ddx-copy-changes';

export type SavedCopy = { format: number; archive: Blob; revision: string };

export class CopyStorageError extends Error {
	override name = 'CopyStorageError';
}

async function access<T>(operation: () => Promise<T>, writing = false): Promise<T> {
	try {
		return await operation();
	} catch (err) {
		throw new CopyStorageError(
			err instanceof Error &&
				(err.name === 'QuotaExceededError' ||
					/(?:no space|disk (?:is )?full|not enough (?:disk )?space|ENOSPC)/i.test(err.message))
				? 'This browser profile is out of space. Free some space and try again.'
				: writing
					? 'Could not save the documents. Check available disk space and this browser’s storage settings.'
					: 'Could not access this browser profile’s document storage. Check the browser’s storage settings and try again.',
			{ cause: err }
		);
	}
}

function openStore(create: boolean): Promise<IDBDatabase | undefined> {
	return new Promise((resolve, reject) => {
		const request = indexedDB.open(copyDatabase, 1);
		let absent = false;
		request.onupgradeneeded = () => {
			if (create) request.result.createObjectStore('copy');
			else {
				absent = true;
				request.transaction?.abort();
			}
		};
		request.onerror = () => (absent ? resolve(undefined) : reject(request.error));
		request.onblocked = () => reject(new Error('The copy is open in another browser connection'));
		request.onsuccess = () => {
			request.result.onversionchange = () => request.result.close();
			resolve(request.result);
		};
	});
}

export function readSavedCopy() {
	return access(async () => {
		const db = await openStore(false);
		if (!db) return undefined;
		try {
			return await new Promise<SavedCopy | undefined>((resolve, reject) => {
				const request = db.transaction('copy').objectStore('copy').get('snapshot');
				request.onsuccess = () => resolve(request.result);
				request.onerror = () => reject(request.error);
			});
		} finally {
			db.close();
		}
	});
}

export function writeSavedCopy(copy: SavedCopy) {
	return access(async () => {
		const db = await openStore(true);
		if (!db) throw new Error('Could not open document storage');
		try {
			await new Promise<void>((resolve, reject) => {
				const tx = db.transaction('copy', 'readwrite', { durability: 'strict' });
				const write = tx.objectStore('copy').put(copy, 'snapshot');
				tx.oncomplete = () => resolve();
				tx.onabort = () => reject(write.error ?? tx.error);
			});
		} finally {
			db.close();
		}
	}, true);
}

export function deleteSavedCopy() {
	return access(
		() =>
			new Promise<void>((resolve, reject) => {
				const request = indexedDB.deleteDatabase(copyDatabase);
				request.onsuccess = () => resolve();
				request.onerror = () => reject(request.error);
				request.onblocked = () =>
					reject(new Error('The copy is open in another browser connection'));
			})
	);
}
