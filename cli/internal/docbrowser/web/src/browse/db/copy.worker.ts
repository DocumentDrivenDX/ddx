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
			const body = await withRequestTimeout(async (signal) => {
				const response = await post('/api/sync', token, { format, position: before?.position ?? '' }, signal);
				if (!response.body || !response.headers.get('Content-Type')?.startsWith('application/x-ndjson'))
					throw new Error('Invalid copy response');
				return new Uint8Array(await response.arrayBuffer());
			});
			return () => applySync(db, body);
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
	return readBackend();
}

function readBackend() {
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
			if (disk && disk.format !== format) {
				if (backend || saved) {
					throw new CopyStorageError('The saved copy was updated. Reload this page to open it.');
				}
				await deleteSavedCopy();
				await load(undefined);
				return {
					copy: undefined,
					problem: 'The saved copy used a different format and was cleared.'
				};
			}
			if (disk && (saved?.revision !== disk.revision || !backend)) {
				try {
					await load(disk);
					if (!(await copyStatus(readBackend().db, format)))
						throw new Error('Missing copy data');
				} catch {
					await deleteSavedCopy();
					await load(undefined);
					return { copy: undefined, problem: 'The saved copy could not be read and was cleared.' };
				}
			}
			return { copy: backend && disk ? await copyStatus(backend.db, format) : undefined };
		})
	);
}

async function sync(token: string, save = true) {
	return navigator.locks.request(copyLock, { ifAvailable: true }, async (lock) => {
		if (!lock)
			throw new CopyStorageError('The copy is updating in another tab. Try Refresh again shortly.');
		let storageProblem: string | undefined;
		const current = await change(async () => {
			let disk: SavedCopy | undefined;
			try {
				disk = await readSavedCopy();
			} catch (err) {
				if (saved || !(err instanceof CopyStorageError)) throw err;
				storageProblem = err.message;
				save = false;
			}
			if ((disk && disk.format !== format) || (saved && !disk)) {
				throw new CopyStorageError('The saved copy changed. Reload this page and sign in again.');
			}
			if (disk && saved?.revision !== disk.revision) {
				await load(disk);
				// Publish the adopted catalog before another network wait. The
				// next sync can use its position without mixing generations.
				return {
					adopted: true as const,
					reset: false,
					saved: true,
					storageProblem: undefined,
					copy: await copyStatus(readBackend().db, format)
				};
			}
			if (saved && !save)
				throw new CopyStorageError('Could not prepare the offline page. Try Refresh again.');
			return (backend ??= await open());
		});
		if ('adopted' in current) return current;

		const apply = await current.prepare(token);
		return change(async () => {
			const reset = await apply();
			if (reset) {
				await maintainDocumentCopy(current.db).catch((err: unknown) =>
					console.warn('Document copy maintenance failed', err)
				);
			}
			const copy = await copyStatus(current.db, format);
			if (copy && save && (reset || !saved)) {
				try {
					const archive = await current.db.dumpDataDir('gzip');
					const next = { format, archive, revision: crypto.randomUUID() };
					await writeSavedCopy(next);
					saved = next;
				} catch (err) {
					if (saved) {
						// Keep queries on the last durable copy if storage
						// refuses a replacement after SQL has committed.
						await load(saved);
						throw err;
					}
					await deleteSavedCopy().catch(() => {});
					storageProblem =
						err instanceof CopyStorageError ? err.message : 'Could not save the documents.';
				}
			}
			return { reset, adopted: false as const, saved: Boolean(saved), copy, storageProblem };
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
	| { method: 'sync'; argument: string; save?: boolean }
	| { method: 'search'; argument: string }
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
					: data.method === 'sync'
						? await sync(data.argument, data.save)
						: await methods.search(data.argument);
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
