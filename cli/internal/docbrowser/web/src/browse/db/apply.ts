import type { PGlite } from '@electric-sql/pglite';
import { format, schema } from './schema';
import { type Link, type Node } from './weft';

// The server publishes native Truss copy items in one NDJSON answer. The
// ordinary page applies them into the same node and link rows the queries
// read; a Weft build swaps the engine, not the wire format. Every answer is a
// full replacement, so only node and link items exist on the wire; anything
// else is rejected.
const documentAddressType = ['ddx-doc-browser', 'docs', 'Document'];
const linkAddressType = ['ddx-doc-browser', 'docs', 'links'];
// The wire address fixes the record family; rows keep the ref type the
// scanner publishes so saved copies and queries stay comparable.
const documentRowType = 'document';
const linkRowType = 'depends_on';

type Cell = { kind: string; text?: string };
type Address = { type: unknown; key: unknown };

type Header = {
	reset: true;
	source: string;
	projects: { name: string }[];
	failed_projects: { name: string; reason: string }[];
	content: unknown[];
	issues: unknown[];
	assets: unknown[];
};

type NodeRow = { type: string; key: [string, string]; fields: Record<string, unknown> };
type EndpointRow = { type: string; key: [string, string] };
type LinkRow = {
	type: string;
	key: [string, string];
	source: EndpointRow;
	target: EndpointRow;
	fields: Record<string, unknown>;
};

function sameType(value: unknown, expected: string[]): boolean {
	return Array.isArray(value) && value.length === expected.length && expected.every((part, index) => value[index] === part);
}

function cells(value: unknown, count: number): [string, string] | [string] {
	if (!Array.isArray(value) || value.length !== count) throw new Error('Invalid graph address');
	const texts = value.map((cell: Cell) => {
		if (!cell || cell.kind !== 'string' || typeof cell.text !== 'string' || !cell.text)
			throw new Error('Invalid graph address');
		return cell.text;
	});
	return (texts.length === 2 ? [texts[0], texts[1]] : [texts[0]]) as [string, string] | [string];
}

function payload(value: { values?: { payload?: Cell } }): Record<string, unknown> {
	const cell = value.values?.payload;
	if (!cell || cell.kind !== 'string' || typeof cell.text !== 'string')
		throw new Error('Invalid graph payload');
	let fields: unknown;
	try {
		fields = JSON.parse(cell.text);
	} catch {
		throw new Error('Invalid graph payload');
	}
	if (!fields || typeof fields !== 'object' || Array.isArray(fields))
		throw new Error('Invalid graph payload');
	return fields as Record<string, unknown>;
}

function nodeRow(node: Node): NodeRow {
	if (!sameType(node.type, documentAddressType)) throw new Error('Invalid document address');
	const [project, id] = cells(node.key, 2) as [string, string];
	const fields = payload(node);
	if (typeof fields.title !== 'string' || typeof fields.path !== 'string')
		throw new Error('Invalid document metadata');
	return { type: documentRowType, key: [project, id], fields };
}

function splitLinkKey(text: string): [string, string] {
	const cut = text.indexOf('/');
	if (cut < 1 || cut === text.length - 1) throw new Error('Invalid link address');
	return [text.slice(0, cut), text.slice(cut + 1)];
}

// Wire link endpoints carry addresses only; the node records themselves
// travel as their own items.
function endpointRow(ref: unknown): EndpointRow {
	const address = ref as Address;
	if (!address || !sameType(address.type, documentAddressType))
		throw new Error('Invalid document address');
	return { type: documentRowType, key: cells(address.key, 2) as [string, string] };
}

function linkRow(link: Link): LinkRow {
	if (!sameType(link.type, linkAddressType)) throw new Error('Invalid link address');
	const [text] = cells(link.key, 1) as [string];
	return {
		type: linkRowType,
		key: splitLinkKey(text),
		source: endpointRow(link.source),
		target: endpointRow(link.target),
		fields: payload(link)
	};
}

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

// applySync consumes one raw sync answer and reports whether it replaced the
// whole copy. An unchanged answer only refreshes the stored timestamp.
export async function applySync(db: PGlite, body: Uint8Array): Promise<boolean> {
	let header: Header | undefined;
	let end: { position?: unknown; items?: unknown } | undefined;
	const nodes: NodeRow[] = [];
	const links: LinkRow[] = [];
	const seen = new Set<string>();
	let count = 0;
	let buffer = '';
	const decoder = new TextDecoder('utf-8', { fatal: true });
	buffer += decoder.decode(body);
	const lines = buffer.split('\n');
	const trailing = lines.pop();
	if (trailing !== '') throw new Error('Incomplete graph copy');
	for (const line of lines) {
		let value: unknown;
		try {
			value = JSON.parse(line);
		} catch {
			throw new Error('Invalid copy message');
		}
		if (!value || typeof value !== 'object') throw new Error('Invalid copy message');
		const record = value as Record<string, unknown>;
		if ('position' in record) {
			if (end) throw new Error('Unexpected message after end of copy');
			end = record;
		} else if ('reset' in record) {
			if (header || end || count) throw new Error('Invalid copy header');
			header = headerOf(record);
		} else if (!header) {
			throw new Error('Invalid graph copy message');
		} else if ('node' in record) {
			const row = nodeRow(record.node as Node);
			const id = JSON.stringify(['node', row.key]);
			if (seen.has(id)) throw new Error('Duplicate graph item');
			seen.add(id);
			nodes.push(row);
			count++;
		} else if ('link' in record) {
			const row = linkRow(record.link as Link);
			const id = JSON.stringify(['link', row.key, row.source.key, row.target.key]);
			if (seen.has(id)) throw new Error('Duplicate graph item');
			seen.add(id);
			links.push(row);
			count++;
		} else throw new Error('Invalid graph copy message');
	}
	if (
		!end ||
		typeof end.position !== 'string' ||
		!end.position ||
		end.items !== count
	) {
		throw new Error('Incomplete graph copy');
	}
	const position = end.position;
	if (!header) {
		await db.transaction(async (tx) => {
			const applied = await tx.query(
				'UPDATE sync SET synced_at = now() WHERE format = $1 AND position = $2 RETURNING position',
				[format, position]
			);
			if (!applied.rows.length) throw new Error('Missing full copy');
		});
		return false;
	}
	const retained = new Set(header.failed_projects.map((item) => item.name));
	for (const project of header.projects) retained.delete(project.name);
	await db.transaction(async (tx) => {
		const old = await tx.query<{ format: number }>('SELECT format FROM sync');
		if (old.rows.some((row) => row.format !== format)) {
			await tx.exec('DROP TABLE node, link, project, content, issue, asset, sync');
			await tx.exec(schema);
			retained.clear();
		}
		const keep = [JSON.stringify([...retained])];
		for (const [table, project] of [
			['node', 'key->>0'],
			['link', 'source_key->>0'],
			['content', 'key->>0'],
			['project', 'name'],
			['asset', 'project'],
			['issue', 'project']
		]) {
			await tx.query(
				`DELETE FROM ${table} WHERE ${project} NOT IN (SELECT jsonb_array_elements_text($1::jsonb))`,
				keep
			);
		}
		await tx.exec("DELETE FROM issue WHERE kind = 'project_scan_error'");
		if (nodes.length) {
			await tx.query(
				`INSERT INTO node SELECT * FROM jsonb_to_recordset($1::jsonb)
				AS x(type text, key jsonb, fields jsonb)`,
				[JSON.stringify(nodes)]
			);
		}
		if (links.length) {
			await tx.query(
				`INSERT INTO link SELECT type, key, source->>'type', source->'key',
				target->>'type', target->'key', fields FROM jsonb_to_recordset($1::jsonb)
				AS x(type text, key jsonb, source jsonb, target jsonb, fields jsonb)`,
				[JSON.stringify(links)]
			);
		}
		await tx.exec(`DELETE FROM link WHERE NOT EXISTS
			(SELECT FROM node WHERE (type, key) = (link.source_type, link.source_key))
			OR NOT EXISTS (SELECT FROM node WHERE (type, key) = (link.target_type, link.target_key))`);
		await tx.query(
			`INSERT INTO project SELECT * FROM jsonb_to_recordset($1::jsonb)
			AS x(name text, revision text, dirty boolean, scanned_at timestamptz)`,
			[JSON.stringify(header.projects)]
		);
		await tx.query(
			`INSERT INTO content (key, frontmatter, body) SELECT * FROM jsonb_to_recordset($1::jsonb)
			AS x(key jsonb, frontmatter text, body text)`,
			[JSON.stringify(header.content)]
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
	});
	return true;
}

export async function maintainDocumentCopy(db: PGlite): Promise<void> {
	// Reuse pages and recycle the WAL after replacing a full copy in memory.
	await db.exec('VACUUM');
	await db.exec('CHECKPOINT');
}