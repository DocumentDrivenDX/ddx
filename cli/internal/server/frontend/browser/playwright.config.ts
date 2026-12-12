import { defineConfig } from '@playwright/test';

export default defineConfig({
	testDir: './e2e',
	workers: 1,
	timeout: 60_000,
	use: {
		browserName: 'chromium',
		viewport: { width: 1440, height: 1000 },
		launchOptions: { executablePath: process.env.DDX_BROWSER_CHROMIUM }
	}
});
