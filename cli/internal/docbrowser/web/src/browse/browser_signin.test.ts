import { readFileSync } from 'node:fs';
// @ts-expect-error jsdom does not ship TypeScript declarations.
import { JSDOM } from 'jsdom';
import { expect, it, vi } from 'vitest';

vi.mock('./db/storage', async (load) => ({
	...(await load<typeof import('./db/storage')>()),
	readSavedCopy: async () => undefined
}));

it('signs in when a fresh launch fragment opens in the same tab', async () => {
	const dom = new JSDOM(
		readFileSync(new URL('../../browser/index.html', import.meta.url), 'utf8'),
		{
			url: 'http://127.0.0.1:47100/'
		}
	);
	const { window } = dom;
	const fetch = vi.fn(async () => {
		expect(window.location.hash).toBe('');
		return Response.json({ token: 'session-fixture' });
	});

	vi.stubGlobal('window', window);
	vi.stubGlobal('document', window.document);
	vi.stubGlobal('location', window.location);
	vi.stubGlobal('history', window.history);
	vi.stubGlobal('fetch', fetch);
	try {
		await import('../../browser/main');
		const status = window.document.querySelector('#status');
		expect(status?.textContent).toContain('Not signed in.');
		expect(fetch).not.toHaveBeenCalled();

		window.location.hash = 't=fresh-launch-fixture';
		await vi.waitFor(() => {
			expect(status?.textContent).toContain('Signed in.');
		});
		expect(window.location.hash).toBe('');
		expect(fetch).toHaveBeenCalledExactlyOnceWith('/session', {
			method: 'POST',
			headers: { Authorization: 'Bearer fresh-launch-fixture' },
			credentials: 'omit',
			cache: 'no-store',
			body: undefined
		});
	} finally {
		vi.unstubAllGlobals();
		window.close();
	}
});

it('discloses same-port access before the first copy', () => {
	const document = new JSDOM(
		readFileSync(new URL('../../browser/index.html', import.meta.url), 'utf8')
	).window.document;
	const notice = document.querySelector('#consent p')?.textContent?.replace(/\s+/g, ' ');
	expect(notice).toContain('another program that uses this port can read the saved copy');
});
