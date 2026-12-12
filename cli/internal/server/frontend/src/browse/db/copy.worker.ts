import { applySync, maintainDocumentCopy } from './apply';
import { post, RequestError, RequestTimeoutError, withRequestTimeout } from './network';
import { browseList, copyStatus, readDocument, searchDocuments, type Key } from './queries';
import { format, openDocumentDatabase, schema } from './schema';
import {
	copyLock,
	CopyStorageError,
	deleteSavedCopy,
	readSavedCopy,
	writeSavedCopy,
	type SavedCopy
} from './storage';

declare const __DDX_WEFT_COPY__: boolean;
const copyFormat = __DDX_WEFT_COPY__ ? 2 : format;

async function open(archive?: Blob) {
	if (__DDX_WEFT_COPY__) {
		const [{ loadWeft }, { openWeftDatabase, prepareWeftSync }, { listWeft, readWeft }] =
			await Promise.all([import('./weft'), import('./weft-copy'), import('./weft-queries')]);
		const run = await loadWeft();
		const db = await openWeftDatabase(run, archive);
		return {
			db,
			prepare: (token: string) => prepareWeftSync(db, run, token),
			list: () => listWeft(db, run),
			document: (key: Key) => readWeft(db, run, key),
			search: (query: string) => searchDocuments(db, query, true)
		};
	}

	const db = await openDocumentDatabase(archive);
	try {
		await db.exec(schema);
	} catch (err) {
		await db.close();
		throw err;
	}
	return {
		db,
		prepare: async (token: string) => {
			const before = await copyStatus(db);
			const answer = await withRequestTimeout(async (signal) =>
				(
					await post('/api/sync', token, { format, position: before?.position ?? '' }, signal)
				).json()
			);
			return async () => {
				await applySync(db, answer);
				return 'reset' in answer;
			};
		},
		list: () => browseList(db),
		document: (key: Key) => readDocument(db, key),
		search: (query: string) => searchDocuments(db, query)
	};
}

type Backend = Awaited<ReturnType<typeof open>>;
let backend: Backend | undefined;
let saved: SavedCopy | undefined;
let changing: Promise<unknown> = Promise.resolve();

// The network request does not hold this gate. Local queries wait only while
// applying, publishing or restoring a complete database.
function change<T>(run: () => Promise<T>): Promise<T> {
	const result = changing.then(run);
	changing = result.catch(() => undefined);
	return result;
}

async function read() {
	await changing;
	if (!backend) throw new Error('The copy is unavailable');
	return backend;
}

async function load(copy: SavedCopy | undefined) {
	const old = backend;
	backend = undefined;
	try {
		await old?.db.close();
		if (copy) backend = await open(copy.archive);
		saved = copy;
	} catch (err) {
		saved = undefined;
		throw err;
	}
}

async function restore() {
	return navigator.locks.request(copyLock, () =>
		change(async () => {
			const disk = await readSavedCopy();
			if (disk && disk.format !== copyFormat) {
				if (backend || saved) {
					throw new CopyStorageError('The saved copy was updated. Reload this page to open it.');
				}
				await deleteSavedCopy();
				await load(undefined);
				return { copy: undefined, incompatible: true };
			}
			if (saved?.revision !== disk?.revision || (!backend && disk)) await load(disk);
			return {
				copy: backend && disk ? await copyStatus(backend.db, copyFormat) : undefined,
				incompatible: false
			};
		})
	);
}

async function sync(token: string) {
	return navigator.locks.request(copyLock, { ifAvailable: true }, async (lock) => {
		if (!lock)
			throw new CopyStorageError('The copy is updating in another tab. Try Refresh again shortly.');
		const current = await change(async () => {
			const disk = await readSavedCopy();
			if ((disk && disk.format !== copyFormat) || (saved && !disk)) {
				throw new CopyStorageError('The saved copy changed. Reload this page and sign in again.');
			}
			if (saved?.revision !== disk?.revision) await load(disk);
			return (backend ??= await open());
		});
		const apply = await current.prepare(token);
		return change(async () => {
			const reset = await apply();
			if (reset) {
				await maintainDocumentCopy(current.db).catch((err: unknown) =>
					console.warn('Document copy maintenance failed', err)
				);
				try {
					const archive = await current.db.dumpDataDir('gzip');
					const next = { format: copyFormat, archive, revision: crypto.randomUUID() };
					await writeSavedCopy(next);
					saved = next;
				} catch (err) {
					// Keep queries on the last durable copy if the browser refuses
					// the complete new archive after the SQL transaction succeeds.
					await load(saved);
					throw err;
				}
			}
			return { reset, copy: await copyStatus(current.db, copyFormat) };
		});
	});
}

const methods = {
	restore,
	sync,
	list: async () => (await read()).list(),
	document: async (key: Key) => (await read()).document(key),
	search: async (query: string) => (await read()).search(query)
};

type Command =
	| { method: 'sync' | 'search'; argument: string }
	| { method: 'document'; argument: Key }
	| { method: 'list' }
	| { method: 'restore' };

self.addEventListener('message', async ({ data }: MessageEvent<Command & { id: number }>) => {
	try {
		const value =
			data.method === 'list' || data.method === 'restore'
				? await methods[data.method]()
				: data.method === 'document'
					? await methods.document(data.argument)
					: await methods[data.method](data.argument);
		self.postMessage({ id: data.id, value });
	} catch (err) {
		self.postMessage({
			id: data.id,
			error: {
				message: err instanceof Error ? err.message : String(err),
				name:
					err instanceof RequestTimeoutError
						? 'RequestTimeoutError'
						: err instanceof Error
							? err.name
							: '',
				status: err instanceof RequestError ? err.status : undefined
			}
		});
	}
});

export type CopyMethods = typeof methods;
export type { Command };
