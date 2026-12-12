import { applySync, maintainDocumentCopy } from './apply';
import { post, RequestError, RequestTimeoutError, withRequestTimeout } from './network';
import { browseList, copyStatus, readDocument, searchDocuments, type Key } from './queries';
import { format, openDocumentDatabase, schema } from './schema';

declare const __DDX_WEFT_COPY__: boolean;

async function open() {
	if (__DDX_WEFT_COPY__) {
		const [{ loadWeft }, { openWeftDatabase, syncWeft }, { listWeft, readWeft }] =
			await Promise.all([import('./weft'), import('./weft-copy'), import('./weft-queries')]);
		const run = await loadWeft();
		const db = await openWeftDatabase(run);
		return {
			sync: async (token: string) => {
				const reset = await syncWeft(db, run, token);
				if (reset) await maintain(db);
				return { reset, copy: await copyStatus(db, 2) };
			},
			list: () => listWeft(db, run),
			document: (key: Key) => readWeft(db, run, key),
			search: (query: string) => searchDocuments(db, query, true)
		};
	}

	const db = await openDocumentDatabase();
	try {
		await db.exec(schema);
	} catch (err) {
		await db.close();
		throw err;
	}
	return {
		sync: async (token: string) => {
			const before = await copyStatus(db);
			const answer = await withRequestTimeout(async (signal) =>
				(
					await post('/api/sync', token, { format, position: before?.position ?? '' }, signal)
				).json()
			);
			await applySync(db, answer);
			const reset = 'reset' in answer;
			if (reset) await maintain(db);
			return { reset, copy: await copyStatus(db) };
		},
		list: () => browseList(db),
		document: (key: Key) => readDocument(db, key),
		search: (query: string) => searchDocuments(db, query)
	};
}

async function maintain(db: Awaited<ReturnType<typeof openDocumentDatabase>>) {
	await maintainDocumentCopy(db).catch((err: unknown) =>
		console.warn('Document copy maintenance failed', err)
	);
}

type Method = keyof Awaited<ReturnType<typeof open>>;
type Command =
	| { method: 'sync' | 'search'; argument: string }
	| { method: 'document'; argument: Key }
	| { method: 'list' };

// PGlite is owned by this worker and opened once, when the reader consents.
let backend: ReturnType<typeof open> | undefined;
self.addEventListener('message', async ({ data }: MessageEvent<Command & { id: number }>) => {
	try {
		const copy = await (backend ??= open().catch((err) => {
			backend = undefined;
			throw err;
		}));
		const value =
			data.method === 'list'
				? await copy.list()
				: data.method === 'document'
					? await copy.document(data.argument)
					: await copy[data.method](data.argument);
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

export type CopyMethods = { [K in Method]: Awaited<ReturnType<typeof open>>[K] };
export type { Command };
