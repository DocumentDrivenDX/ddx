import { expect, test, type Page } from '@playwright/test';
import { spawn } from 'node:child_process';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

async function browserServer(binary: string) {
	const root = await mkdtemp(join(tmpdir(), 'ddx-offline-regression-'));
	const docs = join(root, 'docs');
	const home = join(root, 'home');
	await mkdir(home);
	await mkdir(docs);
	await writeFile(join(root, '.helix.yml'), 'flows: [{root: docs}]\n');
	const document = (id: string, title: string) =>
		writeFile(join(docs, id + '.md'), `---\nddx: {id: ${id}}\n---\n# ${title}\n\n${title} body.\n`);
	await document('ONE', 'One v1');
	const socket = createServer();
	await new Promise<void>((resolve, reject) =>
		socket.once('error', reject).listen(0, '127.0.0.1', resolve)
	);
	const address = socket.address();
	await new Promise<void>((resolve) => socket.close(() => resolve()));
	if (!address || typeof address === 'string') throw new Error('No loopback address');
	const origin = 'http://127.0.0.1:' + address.port;
	const process = spawn(
		binary,
		['doc', 'browse', '--port', String(address.port), '--project', 'test=' + root],
		{
			cwd: root,
			env: {
				...globalThis.process.env,
				HOME: home,
				XDG_STATE_HOME: join(root, 'state'),
				DDX_DISABLE_UPDATE_CHECK: '1'
			}
		}
	);
	let stderr = '';
	process.stderr.on('data', (chunk) => (stderr += String(chunk)));
	const stop = async () => {
		if (process.exitCode !== null || process.signalCode !== null) return;
		const stopped = new Promise((resolve) => process.once('exit', resolve));
		process.kill('SIGTERM');
		await stopped;
	};
	const link = () =>
		new Promise<string>((resolve, reject) => {
			let output = '';
			const onExit = () => reject(new Error('ddx exited: ' + stderr));
			const onData = (chunk: Buffer) => {
				output += String(chunk);
				const found = output.match(/http:\/\/127\.0\.0\.1:\d+\/#t=[^\s]+/);
				if (!found) return;
				process.stdout.off('data', onData);
				process.off('exit', onExit);
				resolve(found[0]);
			};
			process.stdout.on('data', onData);
			process.once('exit', onExit);
		});
	const firstLink = link();
	return {
		origin,
		document,
		firstLink,
		stop,
		newLink: () => {
			const next = link();
			process.stdin.write('\n');
			return next;
		},
		close: async () => {
			await stop();
			await rm(root, { recursive: true, force: true });
		}
	};
}

const normalBinary = process.env.DDX_BROWSER_ORDINARY_BINARY;
const trussBinary = process.env.DDX_BROWSER_BINARY;

async function firstCopy(page: Page, link: string) {
	await page.goto(link);
	await page.getByRole('button', { name: 'Load documents' }).click();
	await expect(page.getByRole('status')).toContainText('Synced');
}

for (const [kind, binary] of [
	['ordinary', normalBinary],
	['Truss', trussBinary]
] as const) {
	test(`clear and load again restores offline navigation (${kind})`, async ({ page, context }) => {
		test.skip(
			!binary || (kind === 'Truss' && process.env.DDX_EXPECT_WEFT_SYNC !== '1'),
			kind === 'Truss'
				? 'Requires the Truss build and DDX_EXPECT_WEFT_SYNC=1'
				: 'Set DDX_BROWSER_ORDINARY_BINARY'
		);
		const server = await browserServer(binary!);
		try {
			await firstCopy(page, await server.firstLink);
			await expect(page.getByRole('status')).toHaveText(
				kind === 'Truss' ? /· truss / : /· ddx$/
			);
			await page.getByRole('button', { name: 'Clear the copy' }).click();
			await expect(page.getByRole('status')).toContainText('Saved copy cleared');
			const launch = new URL(await server.newLink());
			await page.evaluate((hash) => {
				location.hash = hash;
			}, launch.hash);
			await page.getByRole('button', { name: 'Load documents' }).click();
			await expect(page.getByRole('status')).toContainText('Synced');
			await server.stop();
			const reopened = await context.newPage();
			await reopened.goto(server.origin);
			await reopened.getByRole('link', { name: 'One v1' }).click();
			await expect(reopened.getByText('One v1 body.')).toBeVisible();
		} finally {
			await server.close();
		}
	});
}

test('opening an existing archive repairs an incomplete app cache', async ({ page }) => {
	test.skip(!normalBinary, 'Set DDX_BROWSER_ORDINARY_BINARY');
	const server = await browserServer(normalBinary!);
	try {
		await firstCopy(page, await server.firstLink);
		await page.evaluate(async () => {
			const [key] = await caches.keys();
			await (await caches.open(key)).delete('/');
		});
		await page.reload();
		await expect(page.getByRole('link', { name: 'One v1' })).toBeVisible();
		await expect.poll(() => page.evaluate(async () => Boolean(await caches.match('/')))).toBe(true);
	} finally {
		await server.close();
	}
});

test('a poll redraws the list when another tab saved before broadcasting', async ({
	page,
	context
}) => {
	test.skip(!normalBinary, 'Set DDX_BROWSER_ORDINARY_BINARY');
	await context.addInitScript(() => {
		const broadcast = BroadcastChannel.prototype.postMessage;
		BroadcastChannel.prototype.postMessage = function (value) {
			if (value !== 'updated') broadcast.call(this, value);
		};
		const schedule = window.setInterval;
		window.setInterval = ((callback: () => void, delay?: number) => {
			if (delay === 30_000) {
				Object.assign(window, { pollCopy: callback });
				return 0;
			}
			return schedule(callback, delay);
		}) as typeof window.setInterval;
	});
	const server = await browserServer(normalBinary!);
	try {
		await firstCopy(page, await server.firstLink);
		const reader = await context.newPage();
		await reader.goto(await server.newLink());
		await expect(reader.getByRole('status')).toContainText('Synced');
		await expect(reader.getByRole('link', { name: 'One v1' })).toBeVisible();
		await server.document('ONE', 'One v2');
		await server.document('TWO', 'Two v2');
		await page.getByRole('button', { name: 'Refresh' }).click();
		await expect(page.getByRole('link', { name: 'Two v2' })).toBeVisible();
		await expect(page.getByRole('status')).toContainText('Synced');
		await page.close();

		await reader.evaluate(() => (window as unknown as { pollCopy: () => void }).pollCopy());
		await expect(reader.getByRole('link', { name: 'Two v2' })).toBeVisible();
		await expect(reader.getByRole('link', { name: 'One v1' })).toHaveCount(0);
		await reader.getByRole('link', { name: 'One v2' }).click();
		await expect(reader.getByText('One v2 body.')).toBeVisible();
	} finally {
		await server.close();
	}
});

test('the ordinary page reads documents for this visit if saving is refused', async ({ page }) => {
	test.skip(!normalBinary, 'Set DDX_BROWSER_ORDINARY_BINARY');
	await page.addInitScript(() => {
		navigator.serviceWorker.register = async () => {
			throw new DOMException('Browser storage refused', 'SecurityError');
		};
	});
	const server = await browserServer(normalBinary!);
	try {
		await page.goto(await server.firstLink);
		await page.getByRole('button', { name: 'Load documents' }).click();
		await expect(page.getByRole('status')).toContainText('not saved');
		await page.getByRole('link', { name: 'One v1' }).click();
		await expect(page.getByText('One v1 body.')).toBeVisible();
		expect(await page.evaluate(async () => await indexedDB.databases())).toEqual([]);
	} finally {
		await server.close();
	}
});

test('an unreadable archive is cleared and can be loaded again', async ({ page }) => {
	test.skip(!normalBinary, 'Set DDX_BROWSER_ORDINARY_BINARY');
	const server = await browserServer(normalBinary!);
	try {
		await firstCopy(page, await server.firstLink);
		await page.evaluate(async () => {
			await new Promise<void>((resolve, reject) => {
				const open = indexedDB.open('ddx-docs');
				open.onerror = () => reject(open.error);
				open.onsuccess = () => {
					const db = open.result;
					const tx = db.transaction('copy', 'readwrite');
					const store = tx.objectStore('copy');
					const record = store.get('snapshot');
					record.onsuccess = () =>
						store.put({ ...record.result, archive: new Blob(['truncated']) }, 'snapshot');
					tx.oncomplete = () => {
						db.close();
						resolve();
					};
					tx.onabort = () => reject(tx.error);
				};
			});
		});
		await page.reload();
		await expect(page.getByRole('status')).toContainText('could not be read and was cleared');
		await expect(page.getByRole('button', { name: 'Clear the copy' })).toBeVisible();
		await expect(page.getByRole('main')).toBeHidden();
		await firstCopy(page, await server.newLink());
		await expect(page.getByRole('link', { name: 'One v1' })).toBeVisible();
	} finally {
		await server.close();
	}
});
