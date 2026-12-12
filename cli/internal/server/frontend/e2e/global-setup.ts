import { execFileSync } from 'node:child_process';
import * as fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { ddxE2EBinaryPath, ddxE2ERunRoot } from './ddx-binary';

const cliDir = fileURLToPath(new URL('../../../..', import.meta.url));

export default function setup() {
	const runRoot = ddxE2ERunRoot();
	const binary = ddxE2EBinaryPath();
	const ownsRunRoot = !fs.existsSync(binary);
	const tempKeys = ['TMPDIR', 'TMP', 'TEMP'] as const;
	const originalTemp = tempKeys.map((key) => process.env[key]);

	function cleanup() {
		for (const [index, key] of tempKeys.entries()) {
			const value = originalTemp[index];
			if (value === undefined) delete process.env[key];
			else process.env[key] = value;
		}
		if (ownsRunRoot) fs.rmSync(runRoot, { recursive: true, force: true });
	}

	// When reusing a local server, Playwright skips the fixture server command.
	// Build once here so auxiliary fixtures still use the current source tree.
	if (ownsRunRoot) fs.mkdirSync(runRoot, { mode: 0o700 });
	try {
		if (ownsRunRoot) {
			execFileSync('go', ['build', '-buildvcs=false', '-o', binary, '.'], {
				cwd: cliDir,
				stdio: 'inherit'
			});
		}
		const workerTemp = path.join(runRoot, 'worker-tmp');
		fs.mkdirSync(workerTemp, { recursive: true });
		for (const key of tempKeys) process.env[key] = workerTemp;
		return cleanup;
	} catch (err) {
		cleanup();
		throw err;
	}
}
