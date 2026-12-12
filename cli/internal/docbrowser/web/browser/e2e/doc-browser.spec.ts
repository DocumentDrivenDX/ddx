import { chromium, expect, test } from '@playwright/test';
import { spawn } from 'node:child_process';
import { createServer } from 'node:net';
import { mkdtemp, mkdir, rename, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { fileURLToPath } from 'node:url';

const ordinaryBinary =
	process.env.DDX_BROWSER_ORDINARY_BINARY ??
	resolve(dirname(fileURLToPath(import.meta.url)), '../../../../../build/ddx');

async function availablePort(): Promise<number> {
	const socket = createServer();
	return new Promise((resolve, reject) => {
		socket.once('error', reject);
		socket.listen(0, '127.0.0.1', () => {
			const address = socket.address();
			socket.close(() => {
				if (address && typeof address === 'object') resolve(address.port);
				else reject(new Error('No test port'));
			});
		});
	});
}

test('T-UI-1: consent, inert Markdown, local reads, search, refresh and an offline open tab', async ({
	page
}) => {
	const binary = process.env.DDX_BROWSER_BINARY ?? ordinaryBinary;
	const root = await mkdtemp(join(tmpdir(), 'ddx-browser-test-'));
	const projects = ['a', 'b'];
	const weft = process.env.DDX_EXPECT_WEFT_SYNC === '1';
	const home = join(root, 'home');
	await mkdir(home);
	for (const name of projects) {
		await mkdir(join(root, name, 'docs'), { recursive: true });
		await writeFile(join(root, name, '.helix.yml'), 'flows: [{root: docs}]\n');
	}
	await writeFile(
		join(root, 'a/docs/intro.md'),
		`---
ddx: {id: INTRO, depends_on: ['b:TARGET', 'missing:ABSENT']}
---
# Introduction
<script>alert('unexpected')</script>
<a href="javascript:alert('unexpected')">Inert link</a>
[Guide](guide.md)

![dot](dot.png)
`
	);
	await writeFile(
		join(root, 'a/docs/dot.png'),
		Buffer.from(
			'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+j0QAAAABJRU5ErkJggg==',
			'base64'
		)
	);
	await writeFile(
		join(root, 'a/docs/guide.md'),
		'---\nddx: {id: GUIDE}\n---\n# Guide\nA searchable term.\n' +
			'\nA paragraph for the scroll check.\n'.repeat(120)
	);
	await writeFile(
		join(root, 'b/docs/target.md'),
		'---\nddx: {id: TARGET}\n---\n# Cross-project target'
	);
	await writeFile(join(root, 'b/docs/nul.md'), '---\nddx: {id: NUL}\n---\ncontent\0');
	await writeFile(
		join(root, 'b/docs/review-nul.md'),
		'---\nddx: {id: REVIEW, review: "a\\0b"}\n---\n'
	);
	await writeFile(join(root, 'b/docs/id-nul.md'), '---\nddx: {id: "nul\\0id"}\n---\n');
	await writeFile(join(root, 'b/docs/long.md'), '---\nddx: {id: ' + 'x'.repeat(5000) + '}\n---\n');
	await writeFile(
		join(root, 'b/docs/ref-nul.md'),
		'---\nddx: {id: REF, depends_on: ["bad\\0ref"]}\n---\n# Reference fixture'
	);
	const port = await availablePort();
	const args = [
		'doc',
		'browse',
		'--port',
		String(port),
		...projects.flatMap((name) => ['--project', name + '=' + join(root, name)])
	];
	const start = (...extra: string[]) => {
		const proc = spawn(binary, [...args, ...extra], {
			cwd: root,
			env: {
				...process.env,
				HOME: home,
				XDG_STATE_HOME: join(root, 'state'),
				DDX_DISABLE_UPDATE_CHECK: '1'
			}
		});
		let stderr = '';
		proc.stderr.on('data', (chunk) => {
			stderr += String(chunk);
		});
		const url = new Promise<string>((resolve, reject) => {
			proc.on('error', reject);
			proc.on('exit', () => reject(new Error('ddx exited: ' + stderr)));
			let output = '';
			proc.stdout.on('data', (chunk) => {
				output += String(chunk);
				const link = output.match(/http:\/\/127\.0\.0\.1:\d+\/#t=[^\s]+/);
				if (link) resolve(link[0]);
			});
		});
		return { proc, url };
	};
	const stop = async (server: ReturnType<typeof start>) => {
		if (server.proc.exitCode !== null || server.proc.signalCode !== null) return;
		const exit = new Promise((resolve) => server.proc.once('exit', resolve));
		server.proc.kill('SIGTERM');
		await exit;
	};
	await page.addInitScript(() => {
		const schedule = window.setInterval;
		window.setInterval = ((callback: () => void, delay?: number) => {
			if (delay === 30_000) Object.assign(window, { runPeriodicSync: callback });
			return schedule(callback, delay);
		}) as typeof window.setInterval;
		const NativeWorker = Worker;
		window.Worker = class extends NativeWorker {
			override postMessage(message: string) {
				if (typeof message === 'string' && message.includes('# Introduction')) {
					setTimeout(() => super.postMessage(message), 300);
				} else {
					super.postMessage(message);
				}
			}
		};
	});
	const requests: string[] = [];
	page.context().on('request', (request) => {
		const url = new URL(request.url());
		if (url.protocol === 'http:' || url.protocol === 'https:') requests.push(url.pathname);
	});
	page.on('dialog', (dialog) => {
		void dialog.dismiss();
		throw new Error('Document unexpectedly opened a dialog');
	});
	let server = start();
	try {
		await page.goto(await server.url);
		await expect(page.getByRole('button', { name: 'Load documents' })).toBeVisible();
		expect(requests).not.toContain('/api/sync');
		await stop(server);
		await page.getByRole('button', { name: 'Load documents' }).click();
		await expect(page.getByRole('status')).toContainText(
			/Start (ddx|it) and open a new sign-in link/
		);
		server = start();
		const retry = new URL(await server.url);
		const syncResponse = page.waitForResponse(
			(response) => new URL(response.url()).pathname === '/api/sync',
			{ timeout: 0 }
		);
		await page.evaluate((hash) => {
			location.hash = hash;
		}, retry.hash);
		const response = await syncResponse;
		expect(response.ok()).toBe(true);
		await page.waitForFunction(
			() => document.querySelector('#status')?.textContent?.startsWith('Synced'),
			null,
			{ timeout: 0 }
		);
		await expect(page.getByRole('heading', { name: 'Document library' })).toBeVisible();
		await expect(page.getByRole('status')).toContainText('Synced');
		await expect(page.getByText('b · docs/nul.md · document contains a NUL byte')).toBeVisible();
		await expect(page.getByText('docs/review-nul.md', { exact: false })).toContainText('a\\0b');
		await expect(page.getByText('docs/id-nul.md', { exact: false })).toBeVisible();
		await expect(page.getByText('docs/long.md', { exact: false })).toBeVisible();
		if (weft) await expect(page.getByRole('status')).toContainText('truss 0.1.0-dev');
		const baseline = requests.length;
		const main = page.getByRole('main');
		await page.getByRole('link', { name: 'Introduction' }).click();
		await expect(main.getByRole('heading', { name: 'Introduction' })).toBeFocused();
		await expect(main.locator('script')).toHaveCount(0);
		await expect(main.getByRole('img', { name: 'dot' })).toHaveJSProperty('complete', true);
		await expect(main.getByText('project "missing" is not loaded', { exact: false })).toBeVisible();
		await main.getByRole('link', { name: 'Cross-project target' }).click();
		await expect(main.getByRole('heading', { name: 'Cross-project target' })).toBeVisible();
		await main.getByRole('link', { name: 'Introduction' }).click();
		await main.getByRole('link', { name: 'Guide' }).click();
		await expect(main.getByRole('heading', { name: 'Guide' })).toBeVisible();
		await page.getByRole('navigation').getByRole('link', { name: 'Introduction' }).click();
		await page.getByRole('navigation').getByRole('link', { name: 'Guide' }).click();
		await expect(main.getByRole('heading', { name: 'Guide' })).toBeVisible();
		await expect(main.getByRole('heading', { name: 'Introduction' })).toHaveCount(0);
		await page.getByRole('searchbox').fill('SEARCHABLE');
		await page.getByRole('button', { name: 'Search' }).click();
		await expect(main.getByText('A searchable term.', { exact: false })).toBeVisible();
		expect(requests.slice(baseline)).toEqual([]);
		expect(page.url()).not.toContain('SEARCHABLE');
		await main.getByRole('link', { name: 'Guide' }).click();
		await expect(main.getByRole('heading', { name: 'Guide' })).toBeVisible();
		await page.goBack();
		await expect(main.getByRole('heading', { name: 'Search results' })).toBeVisible();
		await page.goBack();
		await expect(main.getByRole('heading', { name: 'Guide' })).toBeVisible();
		await main.evaluate((view) => {
			view.scrollTop = 400;
		});
		await page.getByRole('button', { name: 'Refresh' }).click();
		await expect(page.getByRole('status')).toContainText('Synced');
		await expect.poll(() => main.evaluate((view) => view.scrollTop)).toBe(400);
		await page.goForward();
		await expect(main.getByRole('heading', { name: 'Search results' })).toBeVisible();

		if (weft) {
			await page.context().route(
				'**/api/sync',
				async (route) => {
					const response = await route.fetch();
					expect(response.headers()['content-type']).toBe('application/x-ndjson');
					const lines = (await response.text()).trimEnd().split('\n');
					expect(lines.length).toBeGreaterThan(2);
					lines.pop();
					await route.fulfill({
						status: 200,
						contentType: 'application/x-ndjson',
						body: lines.join('\n') + '\n'
					});
				},
				{ times: 1 }
			);
			await page.getByRole('button', { name: 'Refresh' }).click();
			await expect(page.getByRole('status')).toContainText('Could not load the document copy');
			await expect(main.getByText('A searchable term.', { exact: false })).toBeVisible();
			await page.getByRole('button', { name: 'Refresh' }).click();
			await expect(page.getByRole('status')).toContainText('Synced');
		}
		for (const name of projects) await rename(join(root, name, 'docs'), join(root, name, 'temp'));
		await page.getByRole('button', { name: 'Refresh' }).click();
		await expect(page.getByRole('status')).toContainText('Refresh failed.');
		await Promise.all([
			page.context().waitForEvent('response', {
				predicate: (response) => new URL(response.url()).pathname === '/api/sync'
			}),
			page.evaluate(() => (window as unknown as { runPeriodicSync: () => void }).runPeriodicSync())
		]);
		await expect(page.getByRole('status')).toContainText('Refresh failed.');
		for (const name of projects) await rename(join(root, name, 'temp'), join(root, name, 'docs'));

		await writeFile(
			join(root, 'a/docs/guide.md'),
			'---\nddx: {id: GUIDE}\n---\n# Guide\nUpdated searchable text.'
		);
		await page.getByRole('button', { name: 'Refresh' }).click();
		await expect(main.getByText('Updated searchable text.', { exact: false })).toBeVisible();
		await expect(page.getByRole('status')).toContainText('Synced');
		await page.getByLabel('Project', { exact: true }).selectOption('b');
		await page.getByRole('navigation').getByRole('link', { name: 'Reference fixture' }).click();
		await expect(main.getByText('reference contains a NUL', { exact: false })).toBeVisible();
		await writeFile(join(root, 'b/docs/ref-nul.md'), '---\nddx: [\n');
		await page.getByRole('button', { name: 'Refresh' }).click();
		await expect(page.getByText('docs/ref-nul.md', { exact: false })).toBeVisible();
		await page.goBack();
		await expect(main.getByRole('heading', { name: 'Search results' })).toBeVisible();
		await stop(server);
		await page.getByRole('button', { name: 'Refresh' }).click();
		await expect(page.getByRole('status')).toContainText('ddx is not running');
		await expect(page.getByRole('status')).toContainText('Saved copy from');
		await main.getByRole('link', { name: 'Guide' }).click();
		await expect(main.getByRole('heading', { name: 'Guide' })).toBeVisible();
		await expect(main.getByText('Updated searchable text.')).toBeVisible();

		await rename(join(root, 'b/docs'), join(root, 'b/away'));
		server = start(...(weft ? ['--no-truss'] : []));
		const url = new URL(await server.url);
		await page.evaluate((hash) => {
			location.hash = hash;
		}, url.hash);
		await expect(page.getByText('document root does not exist', { exact: false })).toBeVisible();
		if (weft) await expect(page.getByRole('status')).toHaveText(/· ddx$/);
		await page.getByLabel('Project', { exact: true }).selectOption('a');
		await page.getByRole('navigation').getByRole('link', { name: 'Introduction' }).click();
		await expect(
			main.getByText('project "b" could not be read in the last refresh', { exact: false })
		).toBeVisible();

		await page.getByLabel('Project', { exact: true }).selectOption('b');
		await page.getByRole('link', { name: 'Cross-project target' }).click();
		await expect(main.getByRole('heading', { name: 'Cross-project target' })).toBeVisible();
		expect(
			await page.evaluate(async () => ({
				db: (await indexedDB.databases()).length,
				cache: (await caches.keys()).length,
				local: localStorage.length,
				workers: (await navigator.serviceWorker.getRegistrations()).length
			}))
		).toEqual({ db: 1, cache: 1, local: 0, workers: 1 });
		await page.reload();
		await expect(page.getByRole('status')).toContainText('Not signed in');
		await expect(page.getByRole('main')).toBeVisible();
		const nextLink = new Promise<string>((resolve) => {
			server.proc.stdout.on('data', (chunk) => {
				const token = String(chunk).match(/http:\/\/127\.0\.0\.1:\d+\/#t=[^\s]+/);
				if (token) resolve(token[0]);
			});
		});
		server.proc.stdin.write('\n');

		const profile = join(root, 'chrome-profile');
		const context = await chromium.launchPersistentContext(profile, {
			executablePath: process.env.DDX_BROWSER_CHROMIUM,
			channel: process.env.DDX_BROWSER_CHROMIUM ? undefined : 'chromium'
		});
		const term = 'ddx-private-autofill-probe-4187';
		try {
			const persisted = context.pages()[0];
			const launch = new URL(await nextLink);
			const direct = encodeURIComponent(JSON.stringify(['a', 'GUIDE']));
			await persisted.goto(launch.origin + '/#doc=' + direct);
			await expect(persisted.getByRole('status')).toContainText('Not signed in');
			await persisted.evaluate((hash) => {
				location.hash = hash;
			}, launch.hash);
			await persisted.waitForFunction(
				() => document.querySelector('#status')?.textContent?.startsWith('Signed in.'),
				null,
				{ timeout: 0 }
			);
			const persistedSync = persisted.waitForResponse(
				(response) => new URL(response.url()).pathname === '/api/sync',
				{ timeout: 0 }
			);
			await persisted.getByRole('button', { name: 'Load documents' }).click();
			const response = await persistedSync;
			expect(response.ok()).toBe(true);
			await persisted.waitForFunction(
				() => document.querySelector('#status')?.textContent?.startsWith('Synced'),
				null,
				{ timeout: 0 }
			);
			await expect(persisted.getByRole('heading', { name: 'Guide' })).toBeVisible();
			const search = persisted.getByRole('searchbox');
			await expect(search).toHaveAttribute('autocomplete', 'off');
			await search.pressSequentially(term);
			await search.press('Enter');
			await expect(persisted.getByRole('heading', { name: 'Search results' })).toBeVisible();
			expect(persisted.url()).not.toContain(term);
		} finally {
			await context.close();
		}
		const webData = new DatabaseSync(join(profile, 'Default', 'Web Data'), { readOnly: true });
		try {
			expect(webData.prepare('SELECT value FROM autofill WHERE value = ?').all(term)).toEqual([]);
		} finally {
			webData.close();
		}
	} finally {
		await stop(server);
		await rm(root, { recursive: true, force: true });
	}
});
