import type { PGlite } from '@electric-sql/pglite';
import type { DocumentRow, Issue, Key, Project, Relation } from './queries';
import { address, keyOf, listNodes, metadata, type Link, type Node, type Run } from './weft';

export function listWeft(db: PGlite, run: Run) {
	return db.transaction(async (tx) => ({
		projects: (await tx.query<Project>('SELECT * FROM project ORDER BY name')).rows,
		documents: (await listNodes(tx, run)).map(metadata),
		failures: (
			await tx.query<Issue>(`SELECT * FROM issue i WHERE NOT EXISTS (
			SELECT FROM content c WHERE c.key->>0=i.project AND c.path=i.path
		) ORDER BY project, path, kind, message`)
		).rows
	}));
}

export function readWeft(db: PGlite, run: Run, key: Key) {
	return db.transaction(async (tx) => {
		const ref = address(key);
		const node = (await run(tx, 'node', ref)) as Node | null;
		if (!node) return undefined;
		const docMeta = metadata(node);
		const content = (
			await tx.query<{ frontmatter: string; body: string }>(
				'SELECT frontmatter, body FROM content WHERE key = $1::jsonb',
				[JSON.stringify(key)]
			)
		).rows[0];
		if (!content) return undefined;

		const links = (await run(tx, 'neighborhood', { ...ref, direction: 'both' })) as Link[];
		const ownKey = JSON.stringify(key);
		const neighbors = links.map((link) => {
			const outgoing = JSON.stringify(keyOf(link.source)) === ownKey;
			return {
				link,
				key: keyOf(outgoing ? link.target : link.source),
				direction: outgoing ? 'out' : 'in'
			} as const;
		});
		const labels = (
			await tx.query<DocumentRow>(
				`SELECT key,title,path FROM content
			WHERE key IN (SELECT jsonb_array_elements($1::jsonb))`,
				[JSON.stringify(neighbors.map((row) => row.key))]
			)
		).rows;
		const byKey = new Map(labels.map((label) => [JSON.stringify(label.key), label]));
		const relations: Relation[] = [];
		for (const { link, key, direction } of neighbors) {
			const label = byKey.get(JSON.stringify(key));
			if (!label) continue;
			const { origin, kind } = JSON.parse(link.values.payload?.text ?? '{}');
			relations.push({ ...label, origin, kind, direction });
		}
		relations.sort(
			(a, b) =>
				a.title.localeCompare(b.title) || JSON.stringify(a.key).localeCompare(JSON.stringify(b.key))
		);

		const issues = (
			await tx.query<Issue>(
				'SELECT * FROM issue WHERE project=$1 AND path=$2 ORDER BY kind, message',
				[key[0], docMeta.path]
			)
		).rows;
		const assets = (
			await tx.query<{ path: string; data: Uint8Array }>(
				'SELECT path, data FROM asset WHERE project=$1 AND documents ? $2',
				[key[0], docMeta.path]
			)
		).rows;
		return { doc: { ...docMeta, ...content }, relations, issues, assets };
	});
}
