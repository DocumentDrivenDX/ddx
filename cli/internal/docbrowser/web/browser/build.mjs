import { createHash } from 'node:crypto';
import {
	access,
	copyFile,
	mkdir,
	readdir,
	readFile,
	stat,
	unlink,
	writeFile
} from 'node:fs/promises';
import { extname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';
import { build } from 'vite';

const outDir = fileURLToPath(new URL('../build/browser/', import.meta.url));
const configFile = fileURLToPath(new URL('./vite.config.ts', import.meta.url));
const compressible = new Set(['.js', '.css', '.wasm', '.data']);

await build({ configFile });
await access(join(outDir, 'index.html'));
const weft = process.env.DDX_WEFT_WEB_DIR;
if (weft) {
	await mkdir(join(outDir, 'weft'));
	for (const name of ['weft_wasm.js', 'weft_wasm_bg.wasm']) {
		await copyFile(join(weft, name), join(outDir, 'weft', name));
	}
}
for (const entry of await readdir(outDir, { recursive: true, withFileTypes: true })) {
	if (!entry.isFile() || !compressible.has(extname(entry.name))) continue;
	const path = join(entry.parentPath, entry.name);
	if ((await stat(path)).size <= 100_000) continue;
	await writeFile(path + '.gz', gzipSync(await readFile(path)));
	await unlink(path);
}

const shell = ['/'];
const version = createHash('sha256');
for (const entry of (await readdir(outDir, { recursive: true, withFileTypes: true })).sort((a, b) =>
	join(a.parentPath, a.name).localeCompare(join(b.parentPath, b.name))
)) {
	if (!entry.isFile()) continue;
	const path = join(entry.parentPath, entry.name);
	if (entry.name !== 'index.html') shell.push('/' + path.slice(outDir.length).replace(/\.gz$/, ''));
	version.update(path.slice(outDir.length));
	version.update(await readFile(path));
}
const offline = await readFile(new URL('./offline-worker.js', import.meta.url), 'utf8');
version.update(offline);
await writeFile(
	join(outDir, 'offline-worker.js'),
	offline
		.replace('const shell = [];', 'const shell = ' + JSON.stringify(shell) + ';')
		.replace(
			"const version = '';",
			'const version = ' + JSON.stringify(version.digest('hex')) + ';'
		)
);
