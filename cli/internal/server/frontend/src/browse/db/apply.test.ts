import { afterEach, beforeEach, expect, it } from 'vitest';
import type { PGlite } from '@electric-sql/pglite';
import { applySync } from './apply';
import { browseList, copyStatus, readDocument } from './queries';
import { openDocumentDatabase, schema } from './schema';
import { fullCopy } from './testdata';

let db: PGlite;
beforeEach(async () => {
	db = await openDocumentDatabase();
	await db.exec(schema);
});
afterEach(async () => {
	await db.close();
});

it('retains a project named after restart, removes absent projects, and advances healthy ones', async () => {
	const first = fullCopy(['a', 'b', 'c']);
	first.issues.push({
		project: 'b',
		path: 'docs/doc.md',
		kind: 'unresolved',
		message: 'x: not found'
	});
	first.assets.push({
		project: 'b',
		path: 'docs/unused.png',
		data: 'AQI=',
		documents: ['docs/other.md']
	});
	first.assets.push({
		project: 'b',
		path: 'docs/image.png',
		data: 'AAE=',
		documents: ['docs/doc.md']
	});
	first.links.push({
		type: 'depends_on',
		key: ['b', 'link'],
		source: first.nodes[1],
		target: first.nodes[2],
		fields: { origin: 'body', kind: '' }
	});
	await applySync(db, first);
	const next = fullCopy(['a'], 'restart.1.store');
	next.content[0].body = 'Updated';
	next.failed_projects.push(
		{ name: 'b', reason: 'missing root' },
		{ name: 'd', reason: 'missing project' }
	);
	await applySync(db, next);
	const list = await browseList(db);
	expect(list.projects.map((project) => project.name)).toEqual(['a', 'b']);
	expect(list.failures.map((issue) => issue.message)).toEqual(['missing root', 'missing project']);
	expect((await readDocument(db, ['a', 'doc']))?.doc.body).toBe('Updated');
	const retained = await readDocument(db, ['b', 'doc']);
	expect(retained?.doc.body).toContain('Reference for b');
	expect(retained?.issues[0].message).toBe('x: not found');
	expect(retained?.assets.map((asset) => asset.path)).toEqual(['docs/image.png']);
	expect(retained?.assets[0].data).toEqual(Uint8Array.of(0, 1));
	expect(retained?.relations).toEqual([]);
	await applySync(db, fullCopy(['a', 'b']));
	expect((await browseList(db)).failures).toEqual([]);
});

it('preserves the previous view and cursor when a full transaction fails', async () => {
	await applySync(db, fullCopy(['a']));
	const invalid = fullCopy(['b'], 'restart.1.store');
	invalid.assets.push({
		project: 'b',
		path: 'invalid.png',
		data: '???',
		documents: ['docs/doc.md']
	});
	await expect(applySync(db, invalid)).rejects.toThrow();
	await expect(applySync(db, { position: 'truncated', reset: true })).rejects.toThrow();
	expect((await browseList(db)).projects.map((project) => project.name)).toEqual(['a']);
	expect((await copyStatus(db))?.position).toBe('run.1.store');
});

it('leaves another format untouched until a full copy and serializes concurrent views', async () => {
	await applySync(db, fullCopy(['a']));
	await db.exec('UPDATE sync SET format = 2');
	await applySync(db, { position: 'run.1.store' });
	expect((await db.query('SELECT format FROM sync')).rows).toEqual([{ format: 2 }]);
	const [, view] = await Promise.all([applySync(db, fullCopy(['b', 'c'])), browseList(db)]);
	expect(view.documents.map((doc) => doc.key[0]).join(',')).toBe(
		view.projects.map((project) => project.name).join(',')
	);
	expect((await copyStatus(db))?.position).toBe('run.1.store');
	expect((await browseList(db)).projects.map((project) => project.name)).toEqual(['b', 'c']);
});
