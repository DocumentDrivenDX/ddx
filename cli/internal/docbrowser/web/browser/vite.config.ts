import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';

export default defineConfig({
	root: fileURLToPath(new URL('.', import.meta.url)),
	base: '/',
	define: { __DDX_WEFT_COPY__: JSON.stringify(Boolean(process.env.DDX_WEFT_WEB_DIR)) },
	worker: { format: 'es' },
	build: {
		outDir: '../build/browser',
		emptyOutDir: true,
		modulePreload: { polyfill: false }
	}
});
