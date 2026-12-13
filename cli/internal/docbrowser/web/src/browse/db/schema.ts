import { PGlite } from '@electric-sql/pglite';

// The server publishes one sync format; the Truss copy is the only store.
export const format = 2;

export function openDocumentDatabase(archive?: Blob): Promise<PGlite> {
	return PGlite.create('memory://', {
		startParams: [...PGlite.defaultStartParams, '-c', 'shared_buffers=16MB'],
		...(archive ? { loadDataDir: archive } : {})
	});
}

export const graphSchema = `
CREATE TABLE IF NOT EXISTS node (
	type text, key jsonb, fields jsonb, PRIMARY KEY (type, key)
);
CREATE TABLE IF NOT EXISTS link (
	type text, key jsonb, source_type text NOT NULL, source_key jsonb NOT NULL,
	target_type text NOT NULL, target_key jsonb NOT NULL, fields jsonb, PRIMARY KEY (type, key)
);
CREATE INDEX IF NOT EXISTS link_source ON link(source_type, source_key);
CREATE INDEX IF NOT EXISTS link_target ON link(target_type, target_key);
`;

export const localSchema = `
CREATE TABLE IF NOT EXISTS sync (
	format integer NOT NULL, position text NOT NULL, source text NOT NULL, synced_at timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS project (
	name text PRIMARY KEY, revision text, dirty boolean, scanned_at timestamptz
);
CREATE TABLE IF NOT EXISTS content (key jsonb PRIMARY KEY, frontmatter text, body text, path text, title text);
CREATE TABLE IF NOT EXISTS issue (project text, path text, kind text, message text);
CREATE TABLE IF NOT EXISTS asset (
	project text, path text, data bytea, documents jsonb, PRIMARY KEY (project, path)
);
`;

export const schema = graphSchema + localSchema;
