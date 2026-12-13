import { defineConfig } from 'vitest/config';

export default defineConfig({
	test: {
		expect: { requireAssertions: true },
		testTimeout: 60000,
		hookTimeout: 60000,
		include: ['src/browse/**/*.test.ts']
	}
});
