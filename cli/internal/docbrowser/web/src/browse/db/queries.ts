import type { PGlite } from '@electric-sql/pglite';
import { format } from './schema';

export type Key = [project: string, id: string];
export type DocumentRow = { key: Key; title: string; path: string };
export type Project = { name: string; revision: string; dirty: boolean; scanned_at: Date };
export type Issue = { project: string; path: string; kind: string; message: string };
type Copy = { position: string; source: string; synced_at: Date };
export type Relation = DocumentRow & { origin: string; kind: string; direction: 'out' | 'in' };
const documentFields = "n.key, n.fields->>'title' AS title, n.fields->>'path' AS path";

export async function copyStatus(db: PGlite, selectedFormat = format) {
	return (
		await db.query<Copy>('SELECT position, source, synced_at FROM sync WHERE format = $1', [
			selectedFormat
		])
	).rows[0];
}

export function browseList(db: PGlite) {
	return db.transaction(async (tx) => ({
		projects: (await tx.query<Project>('SELECT * FROM project ORDER BY name')).rows,
		documents: (
			await tx.query<DocumentRow>(`SELECT ${documentFields} FROM node n WHERE type = 'document'
			ORDER BY n.key->>0, lower(n.fields->>'title'), n.key`)
		).rows,
		failures: (
			await tx.query<Issue>(
				`SELECT * FROM issue i WHERE NOT EXISTS (
					SELECT FROM node n WHERE n.type='document' AND n.key->>0=i.project AND n.fields->>'path'=i.path
				) ORDER BY project, path, kind, message`
			)
		).rows
	}));
}

export function readDocument(db: PGlite, key: Key) {
	return db.transaction(async (tx) => {
		const args = [JSON.stringify(key)];
		const doc = (
			await tx.query<DocumentRow & { frontmatter: string; body: string }>(
				`SELECT ${documentFields}, c.frontmatter, c.body FROM node n JOIN content c USING(key)
			WHERE n.type = 'document' AND n.key = $1::jsonb`,
				args
			)
		).rows[0];
		if (!doc) return undefined;
		const relations = (
			await tx.query<Relation>(
				`SELECT ${documentFields}, origin, kind, direction FROM (
			SELECT target_type AS type, target_key AS key, fields->>'origin' AS origin,
				fields->>'kind' AS kind, 'out' AS direction FROM link WHERE source_type='document' AND source_key=$1::jsonb
			UNION ALL
			SELECT source_type, source_key, fields->>'origin', fields->>'kind', 'in'
				FROM link WHERE target_type='document' AND target_key=$1::jsonb
			) r JOIN node n USING(type, key) ORDER BY direction, title, n.key, origin`,
				args
			)
		).rows;
		const issues = (
			await tx.query<Issue>(
				'SELECT * FROM issue WHERE project=$1 AND path=$2 ORDER BY kind, message',
				[key[0], doc.path]
			)
		).rows;
		const assets = (
			await tx.query<{ path: string; data: Uint8Array }>(
				'SELECT path, data FROM asset WHERE project=$1 AND documents ? $2',
				[key[0], doc.path]
			)
		).rows;
		return { doc, relations, issues, assets };
	});
}

export async function searchDocuments(db: PGlite, query: string, fromCopy = false) {
	if (!query.trim()) return [];
	return (
		await db.query<
			DocumentRow & {
				heading: string;
				snippet: string;
				clipped_start: boolean;
				clipped_end: boolean;
			}
		>(
			`
		WITH documents AS (
			${
				fromCopy
					? 'SELECT key, title, path, body FROM content'
					: `SELECT ${documentFields}, c.body FROM content c JOIN node n USING(key) WHERE n.type = 'document'`
			}
		), matches AS (
			SELECT *, strpos(lower(body), lower($1)) AS hit, strpos(lower(title), lower($1)) AS title_hit
			FROM documents
		)
		SELECT key, title, path, coalesce(h.heading, title) AS heading,
		CASE WHEN hit > 0 THEN substring(body FROM greatest(1, hit-45) FOR 150) ELSE title END AS snippet,
		hit > 46 AS clipped_start, hit > 0 AND greatest(1, hit-45)+149 < length(body) AS clipped_end
		FROM matches m LEFT JOIN LATERAL (
			SELECT parts[1] AS heading
			FROM regexp_matches(
				left(m.body, m.hit - 1 + length(split_part(substring(m.body FROM m.hit), chr(10), 1))),
				'^#{1,6}[ ]+([^\\n]+)', 'gn'
			) WITH ORDINALITY AS x(parts, line)
			ORDER BY line DESC LIMIT 1
		) h ON hit > 0
		WHERE hit > 0 OR title_hit > 0 ORDER BY title_hit > 0 DESC, title, key
	`,
			[query.trim()]
		)
	).rows;
}
