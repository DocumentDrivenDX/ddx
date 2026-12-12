import { expect, test } from '@playwright/test';
import { spawn } from 'node:child_process';
import { createServer } from 'node:net';
import { mkdtemp, mkdir, rename, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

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
	const binary = process.env.DDX_BROWSER_BINARY;
	if (!binary)
		throw new Error('Set DDX_BROWSER_BINARY to a ddx binary with the embedded browser build');
	const root = await mkdtemp(join(tmpdir(), 'ddx-browser-test-'));
	const projects = ['a', 'b'];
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
		'---\nddx: {id: GUIDE}\n---\n# Guide\nA searchable term.'
	);
	await writeFile(
		join(root, 'b/docs/target.md'),
		'---\nddx: {id: TARGET}\n---\n# Cross-project target'
	);
	const port = await availablePort();
	const args = [
		'doc',
		'browse',
		'--port',
		String(port),
		...projects.flatMap((name) => ['--project', name + '=' + join(root, name)])
	];
	const start = () => {
		const proc = spawn(binary, args, {
			cwd: root,
			env: { ...process.env, DDX_DISABLE_UPDATE_CHECK: '1' }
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
	page.on('request', (request) => {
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
		await page.getByRole('button', { name: 'Load documents' }).click();
		await expect(page.getByRole('heading', { name: 'Document library' })).toBeVisible();
		await expect(page.getByRole('status')).toContainText('Synced');
		const baseline = requests.length;
		const main = page.getByRole('main');
		await page.getByRole('link', { name: 'Introduction' }).click();
		await expect(main.getByRole('heading', { name: 'Introduction' })).toBeVisible();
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

		await writeFile(
			join(root, 'a/docs/guide.md'),
			'---\nddx: {id: GUIDE}\n---\n# Guide\nUpdated searchable text.'
		);
		await page.getByRole('button', { name: 'Refresh' }).click();
		await expect(main.getByText('Updated searchable text.', { exact: false })).toBeVisible();
		await stop(server);
		await page.getByRole('button', { name: 'Refresh' }).click();
		await expect(page.getByRole('status')).toContainText('ddx is not running');
		await main.getByRole('link', { name: 'Guide' }).click();
		await expect(main.getByRole('heading', { name: 'Guide' })).toBeVisible();
		await expect(main.getByText('Updated searchable text.')).toBeVisible();

		await rename(join(root, 'b/docs'), join(root, 'b/away'));
		server = start();
		const url = new URL(await server.url);
		await page.evaluate((hash) => {
			location.hash = hash;
		}, url.hash);
		await expect(page.getByText('document root does not exist', { exact: false })).toBeVisible();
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
		).toEqual({ db: 0, cache: 0, local: 0, workers: 0 });
		await page.reload();
		await expect(page.getByRole('status')).toContainText('Not signed in');
		await expect(page.getByRole('main')).toBeHidden();
	} finally {
		await stop(server);
		await rm(root, { recursive: true, force: true });
	}
});
