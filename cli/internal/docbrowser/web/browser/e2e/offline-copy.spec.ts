import { expect, test } from '@playwright/test';
import { spawn } from 'node:child_process';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

async function port() {
	const server = createServer();
	await new Promise<void>((resolve, reject) =>
		server.once('error', reject).listen(0, '127.0.0.1', resolve)
	);
	const address = server.address();
	await new Promise<void>((resolve) => server.close(() => resolve()));
	if (!address || typeof address === 'string') throw new Error('No loopback port');
	return address.port;
}

const variants = [
	['ordinary', process.env.DDX_BROWSER_ORDINARY_BINARY],
	['Truss', process.env.DDX_BROWSER_BINARY]
] as const;

for (const [variant, selectedBinary] of variants) {
	test(`offline saved copy survives failed updates and clears across tabs (${variant})`, async ({
		page,
		context
	}) => {
		test.skip(
			!selectedBinary || (variant === 'Truss' && process.env.DDX_EXPECT_WEFT_SYNC !== '1'),
			variant === 'Truss'
				? 'Requires the Truss build and DDX_EXPECT_WEFT_SYNC=1'
				: 'Set DDX_BROWSER_ORDINARY_BINARY'
		);
		const root = await mkdtemp(join(tmpdir(), 'ddx-offline-test-'));
		const home = join(root, 'home');
		const docs = join(root, 'docs');
		await mkdir(home);
		await mkdir(docs);
		await writeFile(join(root, '.helix.yml'), 'flows: [{root: docs}]\n');
		const guide = join(docs, 'guide.md');
		const introduction = join(docs, 'intro.md');
		const guideText = (title: string, body: string) =>
			'---\nddx: {id: GUIDE}\n---\n# ' + title + '\n\n' + body + '\n';
		const originalGuide = guideText('Guide', 'A durable search phrase.');
		await writeFile(guide, originalGuide);
		await writeFile(
			introduction,
			'---\nddx: {id: INTRO}\n---\n# Introduction\n\n[Guide](guide.md)\n'
		);
		const netPort = await port();
		const origin = 'http://127.0.0.1:' + netPort;
		const proc = spawn(
			selectedBinary!,
			['doc', 'browse', '--port', String(netPort), '--project', 'docs=' + root],
			{
				cwd: root,
				env: {
					...process.env,
					HOME: home,
					XDG_STATE_HOME: join(root, 'state'),
					DDX_DISABLE_UPDATE_CHECK: '1'
				}
			}
		);
		let stderr = '';
		proc.stderr.on('data', (chunk) => (stderr += String(chunk)));
		function nextLink() {
			return new Promise<string>((resolve, reject) => {
				let output = '';
				const onData = (chunk: Buffer) => {
					output += String(chunk);
					const link = output.match(/http:\/\/127\.0\.0\.1:\d+\/#t=[^\s]+/);
					if (link) {
						proc.stdout.off('data', onData);
						proc.off('exit', onExit);
						resolve(link[0]);
					}
				};
				const onExit = () => reject(new Error('ddx exited: ' + stderr));
				proc.on('exit', onExit);
				proc.stdout.on('data', onData);
			});
		}
		async function stop() {
			if (proc.exitCode !== null || proc.signalCode !== null) return;
			const done = new Promise((resolve) => proc.once('exit', resolve));
			proc.kill('SIGTERM');
			await done;
		}
		async function counts(tab: typeof page) {
			return tab.evaluate(async () => ({
				databases: (await indexedDB.databases()).map((db) => db.name),
				caches: (await caches.keys()).length,
				workers: (await navigator.serviceWorker.getRegistrations()).length
			}));
		}
		try {
			await page.goto(await nextLink());
			const load = page.getByRole('button', { name: 'Load documents' });
			await expect(load).toBeVisible();
			const consent = page.getByRole('region', { name: 'Save a copy of the documents' });
			await expect(consent).toContainText('on this computer without encryption');
			await expect(consent).toContainText('Anyone who can use this browser profile');
			expect(await counts(page)).toEqual({ databases: [], caches: 0, workers: 0 });
			await load.click();
			await expect(page.getByRole('status')).toContainText('Synced');
			await expect(page.getByRole('status')).toHaveText(
				variant === 'Truss' ? /· truss / : /· ddx$/
			);
			expect(await counts(page)).toEqual({ databases: ['ddx-docs'], caches: 1, workers: 1 });
			const cached = await page.evaluate(async () => {
				const [key] = await caches.keys();
				return (await (await caches.open(key)).keys()).map(
					(request) => new URL(request.url).pathname
				);
			});
			expect(cached).toContain('/');
			expect(cached.some((path) => path.startsWith('/api/') || path === '/session')).toBe(false);

			// A failed atomic IndexedDB replacement must leave both the live
			// and reopened copies on the last committed generation.
			const worker = page.workers().find((candidate) => candidate.url().includes('copy.worker'));
			expect(worker).toBeDefined();
			await worker!.evaluate(() => {
				const put = IDBObjectStore.prototype.put;
				IDBObjectStore.prototype.put = function (...args) {
					if (this.name === 'copy') throw new DOMException('Disk full', 'QuotaExceededError');
					return put.apply(this, args);
				};
			});
			await writeFile(guide, guideText('Over quota', 'A generation refused by browser storage.'));
			await page.getByRole('button', { name: 'Refresh' }).click();
			await expect(page.getByRole('status')).toContainText('out of space');
			await page.getByRole('link', { name: 'Guide' }).click();
			await expect(page.getByText('A durable search phrase.')).toBeVisible();
			await page.reload();
			await expect(page.getByText('A durable search phrase.')).toBeVisible();

			// A copy produced in a different format is discarded. No local
			// browsing is allowed from that snapshot before a fresh full load.
			await page.evaluate(async () => {
				await new Promise<void>((resolve, reject) => {
					const open = indexedDB.open('ddx-docs');
					open.onerror = () => reject(open.error);
					open.onsuccess = () => {
						const db = open.result;
						const tx = db.transaction('copy', 'readwrite');
						const store = tx.objectStore('copy');
						const read = store.get('snapshot');
						read.onsuccess = () => store.put({ ...read.result, format: 99 }, 'snapshot');
						tx.oncomplete = () => {
							db.close();
							resolve();
						};
						tx.onabort = () => reject(tx.error);
					};
				});
			});
			await page.reload();
			await expect(page.getByRole('status')).toContainText('different format and was cleared');
			await expect(page.getByRole('main')).toBeHidden();
			expect((await counts(page)).databases).toEqual([]);
			const freshLink = nextLink();
			proc.stdin.write('\n');
			await writeFile(guide, originalGuide);
			// Restarting the library is an explicit operator action.
			const launch = new URL(await freshLink);
			await page.evaluate((hash) => {
				location.hash = hash;
			}, launch.hash);
			await load.click();
			await expect(page.getByRole('status')).toContainText('Synced');
			await page.getByRole('button', { name: 'Refresh' }).click();
			await expect(page.getByRole('link', { name: 'Guide' })).toBeVisible();

			const second = await context.newPage();
			await second.goto(origin);
			await expect(second.getByRole('status')).toContainText('Not signed in');
			await expect(second.getByRole('status')).toContainText('Saved copy from');
			await expect(second.getByRole('button', { name: 'Refresh' })).toBeDisabled();

			// Hold a refresh before the response, read from the other tab, and
			// close the tab that owns the write before releasing the response.
			await writeFile(guide, guideText('Still downloading', 'An unpublished second generation.'));
			const arrived = Promise.withResolvers<void>();
			const release = Promise.withResolvers<void>();
			await context.route(
				'**/api/sync',
				async (route) => {
					arrived.resolve();
					await release.promise;
					await route.abort().catch(() => {});
				},
				{ times: 1 }
			);
			await page.getByRole('button', { name: 'Refresh' }).click();
			await arrived.promise;
			await second.getByRole('link', { name: 'Introduction' }).click();
			await second.getByRole('main').getByRole('link', { name: 'Guide' }).click();
			await expect(second.getByText('A durable search phrase.')).toBeVisible();
			await page.close();
			release.resolve();

			await stop();
			await second.close();
			const reopened = await context.newPage();
			await reopened.goto(origin);
			await expect(reopened.getByRole('status')).toContainText('Saved copy from');
			await reopened.getByRole('searchbox').fill('durable search');
			await reopened.getByRole('button', { name: 'Search' }).click();
			await expect(reopened.getByRole('main').getByText(/durable search/)).toBeVisible();
			const reader = await context.newPage();
			await reader.goto(origin);
			await expect(reader.getByRole('link', { name: 'Guide' })).toBeVisible();
			await reopened.getByRole('button', { name: 'Clear the copy' }).click();
			for (const tab of [reopened, reader]) {
				await expect(tab.getByRole('status')).toContainText('Saved copy cleared');
				await expect(tab.getByRole('main')).toBeHidden();
				expect(await counts(tab)).toEqual({ databases: [], caches: 0, workers: 0 });
			}
			await reopened.close();
			await reader.close();
			const empty = await context.newPage();
			await expect(empty.goto(origin)).rejects.toThrow();
			await empty.close();
		} finally {
			await stop();
			await rm(root, { recursive: true, force: true });
		}
	});
}
