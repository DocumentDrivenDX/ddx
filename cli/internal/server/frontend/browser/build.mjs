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
