import { afterEach, beforeEach, expect, it } from 'vitest';
import type { PGlite } from '@electric-sql/pglite';
import { applySync } from './apply';
import { browseList, copyStatus, readDocument } from './queries';
import { openDocumentDatabase, schema } from './schema';
import { encode, fullCopy, tail } from './testdata';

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
	expect(await applySync(db, encode(first))).toBe(true);
	const next = fullCopy(['a'], 'restart.1.store');
	next.content[0].body = 'Updated';
	next.failed_projects.push(
		{ name: 'b', reason: 'missing root' },
		{ name: 'd', reason: 'missing project' }
	);
	await applySync(db, encode(next));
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
	await applySync(db, encode(fullCopy(['a', 'b'])));
	expect((await browseList(db)).failures).toEqual([]);
});

it('applies a retained-project answer to a held copy and to a fresh copy', async () => {
	// Mirrors the server answer after a restart whose scan of b failed: the
	// header names b only in failed_projects and b's records stay out of the
	// items, so nothing collides with a copy the browser already holds.
	const retained = fullCopy(['a'], 'restart.1.store');
	retained.content[0].body = '# Updated A';
	retained.failed_projects.push({ name: 'b', reason: 'missing root' });
	const answer = encode(retained);

	// The browser holds b from the previous full copy; applying the answer
	// updates a and keeps everything it saved for b.
	await applySync(db, encode(fullCopy(['a', 'b'], 'run.1.store')));
	expect(await applySync(db, answer)).toBe(true);
	const list = await browseList(db);
	expect(list.projects.map((project) => project.name)).toEqual(['a', 'b']);
	expect(list.failures.map((failure) => failure.message)).toEqual(['missing root']);
	expect((await readDocument(db, ['a', 'doc']))?.doc.body).toBe('# Updated A');
	expect((await readDocument(db, ['b', 'doc']))?.doc.body).toContain('Reference for b');
	expect((await copyStatus(db))?.position).toBe('restart.1.store');

	// A fresh browser applies the same answer: a lists with content, and b
	// has no documents at all instead of contentless ones.
	const fresh = await openDocumentDatabase();
	try {
		await fresh.exec(schema);
		expect(await applySync(fresh, answer)).toBe(true);
		const freshList = await browseList(fresh);
		expect(freshList.documents.map((row) => row.key)).toEqual([['a', 'doc']]);
		expect(freshList.failures.map((failure) => failure.message)).toEqual(['missing root']);
		expect((await readDocument(fresh, ['a', 'doc']))?.doc.body).toBe('# Updated A');
		expect(await readDocument(fresh, ['b', 'doc'])).toBeUndefined();
		expect((await fresh.query('SELECT count(*)::int AS count FROM content')).rows).toEqual([{ count: 1 }]);
	} finally {
		await fresh.close();
	}
});

it('preserves the previous view and cursor when a full transaction fails', async () => {
	await applySync(db, encode(fullCopy(['a'])));
	const invalid = fullCopy(['b'], 'restart.1.store');
	invalid.assets.push({
		project: 'b',
		path: 'invalid.png',
		data: '???',
		documents: ['docs/doc.md']
	});
	await expect(applySync(db, encode(invalid))).rejects.toThrow();
	const lines = [...JSON.stringify({ reset: true, source: 'truss test' }), '{"node":'];
	await expect(applySync(db, new TextEncoder().encode(lines.join('\n')))).rejects.toThrow();
	await expect(
		applySync(
			db,
			new TextEncoder().encode(
				[
					JSON.stringify({ reset: true, source: 'truss test', projects: [], failed_projects: [], content: [], issues: [], assets: [] }),
					JSON.stringify({ position: 'bad', items: 2 })
				].join('\n') + '\n'
			)
		)
	).rejects.toThrow('Incomplete graph copy');
	expect((await browseList(db)).projects.map((project) => project.name)).toEqual(['a']);
	expect((await copyStatus(db))?.position).toBe('run.1.store');
});

it('refreshes only an unchanged answer and replaces a foreign-format copy', async () => {
	await applySync(db, encode(fullCopy(['a'])));
	expect(await applySync(db, tail('run.1.store'))).toBe(false);
	expect((await copyStatus(db))?.position).toBe('run.1.store');
	await db.exec('UPDATE sync SET format = 1');
	await expect(applySync(db, tail('run.1.store'))).rejects.toThrow('Missing full copy');
	await expect(applySync(db, tail('foreign'))).rejects.toThrow('Missing full copy');
	await applySync(db, encode(fullCopy(['b', 'c'], 'next.1.store')));
	expect((await copyStatus(db))?.position).toBe('next.1.store');
	expect((await db.query('SELECT format FROM sync')).rows).toEqual([{ format: 2 }]);
	const [, view] = await Promise.all([
		applySync(db, encode(fullCopy(['b', 'c'], 'next.2.store'))),
		browseList(db)
	]);
	expect(view.documents.map((doc) => doc.key[0]).join(',')).toBe(
		view.projects.map((project) => project.name).join(',')
	);
	expect((await copyStatus(db))?.position).toBe('next.2.store');
	expect((await browseList(db)).projects.map((project) => project.name)).toEqual(['b', 'c']);
});
