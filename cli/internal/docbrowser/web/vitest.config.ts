import { defineConfig } from 'vitest/config';

export default defineConfig({
	test: {
		expect: { requireAssertions: true },
		include: ['src/browse/**/*.test.ts']
	}
});
