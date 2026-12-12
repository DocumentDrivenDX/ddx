import type { PGlite } from '@electric-sql/pglite';
import { format, schema } from './schema';

const fullFields = [
	'nodes',
	'links',
	'projects',
	'failed_projects',
	'content',
	'issues',
	'assets'
] as const;

export async function applySync(db: PGlite, answer: unknown): Promise<void> {
	if (
		!answer ||
		typeof answer !== 'object' ||
		!('position' in answer) ||
		typeof answer.position !== 'string' ||
		!answer.position
	) {
		throw new Error('Invalid sync position');
	}
	if (Object.keys(answer).length === 1) {
		await db.query('UPDATE sync SET synced_at = now() WHERE format = $1 AND position = $2', [
			format,
			answer.position
		]);
		return;
	}
	if (
		!('reset' in answer) ||
		answer.reset !== true ||
		!('source' in answer) ||
		typeof answer.source !== 'string' ||
		!fullFields.every((field) => Array.isArray((answer as Record<string, unknown>)[field]))
	) {
		throw new Error('Incomplete sync answer');
	}
	const data = answer as Record<string, unknown> as Record<
		(typeof fullFields)[number],
		unknown[]
	> & {
		position: string;
		source: string;
	};
	const retained = new Set<string>();
	for (const failure of data.failed_projects) {
		if (
			!failure ||
			typeof failure !== 'object' ||
			!('name' in failure) ||
			typeof failure.name !== 'string' ||
			!failure.name ||
			!('reason' in failure) ||
			typeof failure.reason !== 'string'
		) {
			throw new Error('Invalid failed project');
		}
		retained.add(failure.name);
	}
	for (const project of data.projects) {
		if (
			!project ||
			typeof project !== 'object' ||
			!('name' in project) ||
			typeof project.name !== 'string' ||
			!project.name
		)
			throw new Error('Invalid project');
		retained.delete(project.name);
	}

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
		await tx.query(
			`INSERT INTO node SELECT * FROM jsonb_to_recordset($1::jsonb)
			AS x(type text, key jsonb, fields jsonb)`,
			[JSON.stringify(data.nodes)]
		);
		await tx.query(
			`INSERT INTO link SELECT type, key, source->>'type', source->'key',
			target->>'type', target->'key', fields FROM jsonb_to_recordset($1::jsonb)
			AS x(type text, key jsonb, source jsonb, target jsonb, fields jsonb)`,
			[JSON.stringify(data.links)]
		);
		await tx.exec(`DELETE FROM link WHERE NOT EXISTS
			(SELECT FROM node WHERE (type, key) = (link.source_type, link.source_key))
			OR NOT EXISTS (SELECT FROM node WHERE (type, key) = (link.target_type, link.target_key))`);
		await tx.query(
			`INSERT INTO project SELECT * FROM jsonb_to_recordset($1::jsonb)
			AS x(name text, revision text, dirty boolean, scanned_at timestamptz)`,
			[JSON.stringify(data.projects)]
		);
		await tx.query(
			`INSERT INTO content (key, frontmatter, body) SELECT * FROM jsonb_to_recordset($1::jsonb)
			AS x(key jsonb, frontmatter text, body text)`,
			[JSON.stringify(data.content)]
		);
		await tx.query(
			`INSERT INTO issue SELECT * FROM jsonb_to_recordset($1::jsonb)
			AS x(project text, path text, kind text, message text) WHERE kind <> 'project_scan_error'
			UNION ALL SELECT name, '.', 'project_scan_error', reason
			FROM jsonb_to_recordset($2::jsonb) AS f(name text, reason text)`,
			[JSON.stringify(data.issues), JSON.stringify(data.failed_projects)]
		);
		await tx.query(
			`INSERT INTO asset SELECT project, path, decode(data, 'base64'), documents
			FROM jsonb_to_recordset($1::jsonb) AS x(project text, path text, data text, documents jsonb)`,
			[JSON.stringify(data.assets)]
		);
		await tx.exec('DELETE FROM sync');
		await tx.query('INSERT INTO sync VALUES ($1, $2, $3, now())', [
			format,
			data.position,
			data.source
		]);
	});
}

export async function maintainDocumentCopy(db: PGlite): Promise<void> {
	// Reuse pages and recycle the WAL after replacing a full copy in memory.
	await db.exec('VACUUM');
	await db.exec('CHECKPOINT');
}
