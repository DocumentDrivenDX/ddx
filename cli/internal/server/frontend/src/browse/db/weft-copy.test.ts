import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { expect, it, vi } from 'vitest';
import { copyStatus, searchDocuments, type Key } from './queries';
import { applyWeftResponse, openWeftDatabase, syncWeft } from './weft-copy';
import { address, weftRunner, type WeftModule } from './weft';
import { listWeft, readWeft } from './weft-queries';

const artifacts = process.env.DDX_WEFT_WEB_DIR;

function stream(...lines: unknown[]) {
	const wire = new TextEncoder().encode(
		lines.map((line) => JSON.stringify(line)).join('\n') + '\n'
	);
	return new ReadableStream<Uint8Array>({
		start(controller) {
			for (let i = 0; i < wire.length; i += 113) controller.enqueue(wire.slice(i, i + 113));
			controller.close();
		}
	});
}

const item = (key: Key, title: string) => ({
	node: {
		...address(key),
		version: '1',
		values: {
			payload: { kind: 'string', text: JSON.stringify({ path: 'docs/' + key[1] + '.md', title }) }
		}
	}
});

const header = (keys: Key[], failed_projects: { name: string; reason: string }[] = []) => ({
	reset: true,
	source: 'truss test',
	projects: [...new Set(keys.map((key) => key[0]))].map((name) => ({
		name,
		dirty: false,
		revision: '',
		scanned_at: '2026-12-12T00:00:00Z'
	})),
	content: keys.map((key) => ({ key, frontmatter: '', body: '# Fixture\n\nSearchable 🙂 term.' })),
	failed_projects,
	assets: [],
	issues: []
});

it.runIf(Boolean(artifacts))(
	'uses format 2 with paged lists, both link directions, retained projects and atomic interrupted sync',
	async () => {
		const url = pathToFileURL(join(artifacts!, 'weft_wasm.js')).href;
		const weft: WeftModule = await import(/* @vite-ignore */ url);
		await (weft.default as (input: unknown) => Promise<unknown>)({
			module_or_path: readFileSync(join(artifacts!, 'weft_wasm_bg.wasm'))
		});
		const run = weftRunner(weft);
		const db = await openWeftDatabase(run);
		try {
			const a: Key = ['a', 'one'];
			const b: Key = ['b', 'two'];
			const others: Key[] = Array.from({ length: 130 }, (_, i) => ['a', 'other-' + i]);
			const link = {
				link: {
					type: ['ddx-doc-browser', 'docs', 'links'],
					key: [{ kind: 'string', text: 'b/link' }],
					source: address(b),
					target: address(a),
					version: '1',
					values: { payload: { kind: 'string', text: '{"origin":"body","kind":""}' } }
				}
			};
			const initial = [
				item(a, 'One'),
				item(b, 'Two'),
				...others.map((key) => item(key, key[1])),
				link
			];
			await db.transaction((tx) =>
				applyWeftResponse(
					tx,
					run,
					stream(header([a, b, ...others]), ...initial, {
						position: 'first',
						items: initial.length
					}),
					null
				)
			);
			expect((await listWeft(db, run)).documents).toHaveLength(132);
			expect((await readWeft(db, run, a))?.relations).toMatchObject([{ key: b, direction: 'in' }]);
			expect((await readWeft(db, run, b))?.relations).toMatchObject([{ key: a, direction: 'out' }]);
			expect(await searchDocuments(db, 'Searchable 🙂', true)).toHaveLength(132);

			await expect(
				db.transaction((tx) =>
					applyWeftResponse(tx, run, stream(header([a]), item(a, 'Changed')), 'first')
				)
			).rejects.toThrow('Incomplete');
			expect((await listWeft(db, run)).documents).toHaveLength(132);
			expect((await copyStatus(db, 2))?.position).toBe('first');

			const partial = header([a], [{ name: b[0], reason: 'unreadable' }]);
			await expect(
				db.transaction((tx) =>
					applyWeftResponse(
						tx,
						run,
						stream(partial, item(a, 'Changed'), { position: 'bad', items: 2 }),
						'first'
					)
				)
			).rejects.toThrow('Incomplete');
			await db.transaction((tx) =>
				applyWeftResponse(
					tx,
					run,
					stream(partial, item(a, 'Changed'), { position: 'next', items: 1 }),
					'first'
				)
			);
			expect((await listWeft(db, run)).documents.map(({ title }) => title)).toEqual([
				'Changed',
				'Two'
			]);
			expect((await readWeft(db, run, a))?.relations).toMatchObject([{ key: b, direction: 'in' }]);
			expect((await listWeft(db, run)).failures).toMatchObject([
				{ project: 'b', message: 'unreadable' }
			]);
			expect(
				await db.transaction((tx) =>
					applyWeftResponse(tx, run, stream({ position: 'next', items: 0 }), 'next')
				)
			).toBe(false);
		} finally {
			await db.close();
		}
	}
);

it('keeps local reads available while the sync response is incomplete', async () => {
	const db = await openWeftDatabase(async () => null);
	let received!: () => void;
	const sent = new Promise<void>((resolve) => (received = resolve));
	let finish!: () => void;
	const body = new ReadableStream<Uint8Array>({
		start(controller) {
			finish = () => controller.error(new Error('interrupted'));
		}
	});
	vi.stubGlobal('fetch', async () => {
		received();
		return new Response(body, { headers: { 'Content-Type': 'application/x-ndjson' } });
	});
	const download = syncWeft(db, async () => null, 'token').catch((error) => error);
	try {
		await sent;
		const readable = await Promise.race([
			db.query('SELECT 1').then(() => true),
			new Promise<boolean>((resolve) => setTimeout(() => resolve(false), 250))
		]);
		expect(readable).toBe(true);
	} finally {
		finish();
		await download;
		await db.close();
		vi.unstubAllGlobals();
	}
});
