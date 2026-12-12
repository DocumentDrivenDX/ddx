import { existsSync } from 'node:fs';
import path from 'node:path';

export function ddxE2ERunRoot(): string {
	const root = process.env.DDX_E2E_RUN_ROOT;
	if (!root) throw new Error('Playwright did not configure a DDx fixture run directory');
	return root;
}

export function ddxE2EBinaryPath(): string {
	return path.join(ddxE2ERunRoot(), process.platform === 'win32' ? 'ddx.exe' : 'ddx');
}

export function ensureDdxE2EBinary(): string {
	const binary = ddxE2EBinaryPath();
	if (!existsSync(binary)) throw new Error(`DDx fixture binary was not built at ${binary}`);
	return binary;
}
