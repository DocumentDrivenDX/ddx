import type { PGlite, Transaction } from '@electric-sql/pglite';
import { post } from './network';
import { localSchema, openDocumentDatabase } from './schema';
import { keyOf, listNodes, metadata, type Item, type Link, type Run } from './weft';

const format = 2;
const batchBytes = 256 * 1024;
const encoder = new TextEncoder();

type Header = {
	reset: true;
	source: string;
	projects: { name: string }[];
	failed_projects: { name: string; reason: string }[];
	content: unknown[];
	issues: unknown[];
	assets: unknown[];
};

function headerOf(value: unknown): Header {
	const header = value as Header;
	if (
		!header ||
		header.reset !== true ||
		typeof header.source !== 'string' ||
		!Array.isArray(header.projects) ||
		!Array.isArray(header.failed_projects) ||
		!Array.isArray(header.content) ||
		!Array.isArray(header.issues) ||
		!Array.isArray(header.assets) ||
		header.projects.some((item) => typeof item?.name !== 'string' || !item.name) ||
		header.failed_projects.some(
			(item) => typeof item?.name !== 'string' || !item.name || typeof item.reason !== 'string'
		)
	) {
		throw new Error('Invalid copy header');
	}
	return header;
}

export async function openWeftDatabase(run: Run) {
	// Recreate the whole database if the existing copy has an old schema.
	// With the in-memory backend a reload already starts with an empty copy.
	async function open() {
		const db = await openDocumentDatabase();
		try {
			await db.exec(localSchema);
			await db.transaction(async (tx) => {
				await run(tx, 'schema');
				await run(tx, 'position');
			});
			return db;
		} catch (err) {
			await db.close();
			throw err;
		}
	}
	try {
		return await open();
	} catch (err) {
		if (err instanceof Error && err.message.includes('format_mismatch')) return open();
		throw err;
	}
}

async function retainedGraph(tx: Transaction, run: Run, projects: Set<string>) {
	const nodes: Item[] = [];
	const links: Link[] = [];
	if (!projects.size) return { nodes, links };
	for (const node of await listNodes(tx, run)) {
		if (!projects.has(keyOf(node)[0])) continue;
		nodes.push({ node });
		links.push(
			...((await run(tx, 'neighborhood', {
				type: node.type,
				key: node.key,
				direction: 'out'
			})) as Link[])
		);
	}
	return { nodes, links };
}

async function replaceLocal(
	tx: Transaction,
	header: Header,
	retained: Set<string>,
	docs: ReturnType<typeof metadata>[],
	position: string
) {
	for (const [table, project] of [
		['content', 'key->>0'],
		['project', 'name'],
		['asset', 'project'],
		['issue', 'project']
	]) {
		await tx.query(
			`DELETE FROM ${table} WHERE ${project} NOT IN (SELECT jsonb_array_elements_text($1::jsonb))`,
			[JSON.stringify([...retained])]
		);
	}
	await tx.exec("DELETE FROM issue WHERE kind = 'project_scan_error'");
	await tx.query(
		`INSERT INTO project SELECT * FROM jsonb_to_recordset($1::jsonb)
		AS x(name text, revision text, dirty boolean, scanned_at timestamptz)`,
		[JSON.stringify(header.projects)]
	);
	await tx.query(
		`INSERT INTO content (key, frontmatter, body, path, title)
		SELECT c.key, c.frontmatter, c.body, n.path, n.title
		FROM jsonb_to_recordset($1::jsonb) AS c(key jsonb, frontmatter text, body text)
		JOIN jsonb_to_recordset($2::jsonb) AS n(key jsonb, path text, title text) USING (key)`,
		[JSON.stringify(header.content), JSON.stringify(docs)]
	);
	await tx.query(
		`INSERT INTO issue SELECT * FROM jsonb_to_recordset($1::jsonb)
		AS x(project text, path text, kind text, message text) WHERE kind <> 'project_scan_error'
		UNION ALL SELECT name, '.', 'project_scan_error', reason
		FROM jsonb_to_recordset($2::jsonb) AS f(name text, reason text)`,
		[JSON.stringify(header.issues), JSON.stringify(header.failed_projects)]
	);
	await tx.query(
		`INSERT INTO asset SELECT project, path, decode(data, 'base64'), documents
		FROM jsonb_to_recordset($1::jsonb) AS x(project text, path text, data text, documents jsonb)`,
		[JSON.stringify(header.assets)]
	);
	await tx.exec('DELETE FROM sync');
	await tx.query('INSERT INTO sync VALUES ($1, $2, $3, now())', [format, position, header.source]);
}

export async function syncWeft(db: PGlite, run: Run, credential: string) {
	return db.transaction(async (tx) => {
		const after = (await run(tx, 'position')) as string | null;
		const controller = new AbortController();
		let timer: ReturnType<typeof setTimeout> | undefined;
		const arm = () => {
			clearTimeout(timer);
			timer = setTimeout(() => controller.abort(), 10_000);
		};
		arm();
		try {
			const response = await post(
				'/api/sync',
				credential,
				{ format, position: after ?? '' },
				controller.signal
			);
			if (
				!response.body ||
				!response.headers.get('Content-Type')?.startsWith('application/x-ndjson')
			)
				throw new Error('Invalid copy response');
			return await applyWeftResponse(tx, run, response.body, after, arm, controller.signal);
		} finally {
			clearTimeout(timer);
			controller.abort();
		}
	});
}

export async function applyWeftResponse(
	tx: Transaction,
	run: Run,
	body: ReadableStream<Uint8Array>,
	after: string | null,
	arm = () => {},
	signal?: AbortSignal
) {
	let header: Header | undefined;
	let end: { position: string; items: number } | undefined;
	let retained = new Set<string>();
	let savedLinks: Link[] = [];
	const seen = new Set<string>();
	const nodes = new Set<string>();
	const docs: ReturnType<typeof metadata>[] = [];
	let buffer = '';
	let count = 0;
	let batch: Item[] = [];
	let bytes = 0;
	async function flush() {
		if (!batch.length) return;
		await run(tx, 'apply', { items: batch });
		batch = [];
		bytes = 0;
	}
	async function add(item: Item, size: number) {
		if (size > 1024 * 1024) throw new Error('Graph item too large');
		const key = 'node' in item ? item.node.key : item.link.key;
		const id = JSON.stringify(['node' in item, key]);
		if (seen.has(id)) throw new Error('Duplicate graph item');
		seen.add(id);
		if ('node' in item) nodes.add(JSON.stringify(keyOf(item.node)));
		if (bytes + size > batchBytes) await flush();
		batch.push(item);
		bytes += size + 1;
	}
	const decoder = new TextDecoder('utf-8', { fatal: true });
	for await (const chunk of body) {
		buffer += decoder.decode(chunk, { stream: true });
		const lines = buffer.split('\n');
		buffer = lines.pop() ?? '';
		for (const line of lines) {
			if (end) throw new Error('Unexpected message after end of copy');
			arm();
			const value = JSON.parse(line);
			if (!value || typeof value !== 'object') throw new Error('Invalid copy message');
			if ('position' in value) {
				end = value;
			} else if ('reset' in value && !header && count === 0) {
				header = headerOf(value);
				retained = new Set(header.failed_projects.map((item) => item.name));
				for (const project of header.projects) retained.delete(project.name);
				const saved = await retainedGraph(tx, run, retained);
				savedLinks = saved.links;
				await run(tx, 'clear');
				for (const item of saved.nodes)
					await add(item, encoder.encode(JSON.stringify(item)).length);
			} else if (header && (value.node || value.link)) {
				const item = value as Item;
				if ('node' in item) docs.push(metadata(item.node));
				await add(item, encoder.encode(line).length);
				count++;
			} else throw new Error('Invalid graph copy message');
		}
	}
	buffer += decoder.decode();
	signal?.throwIfAborted();
	if (buffer || !end || typeof end.position !== 'string' || !end.position || end.items !== count) {
		throw new Error('Incomplete graph copy');
	}
	if (!header) {
		if (after !== end.position || count !== 0) throw new Error('Missing full copy');
		await tx.query('UPDATE sync SET synced_at = now() WHERE position = $1', [end.position]);
		return false;
	}
	for (const link of savedLinks) {
		if (nodes.has(JSON.stringify(keyOf(link.target))))
			await add({ link }, encoder.encode(JSON.stringify({ link })).length);
	}
	await flush();
	await replaceLocal(tx, header, retained, docs, end.position);
	signal?.throwIfAborted();
	await run(tx, 'finish', { position: end.position });
	return true;
}
