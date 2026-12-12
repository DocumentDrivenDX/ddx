// @ts-expect-error jsdom does not ship TypeScript declarations.
import { JSDOM } from 'jsdom';
import { expect, it, vi } from 'vitest';

it('signs in when a fresh launch fragment opens in the same tab', async () => {
	const dom = new JSDOM('<p id="status"></p><article id="document"></article>', {
		url: 'http://127.0.0.1:47100/'
	});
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
		expect(status?.textContent).toBe('Open a new link from the terminal to sign in.');
		expect(fetch).not.toHaveBeenCalled();

		window.location.hash = 't=fresh-launch-fixture';
		await vi.waitFor(() => {
			expect(status?.textContent).toBe('Signed in.');
		});
		expect(window.location.hash).toBe('');
		expect(fetch).toHaveBeenCalledExactlyOnceWith('/session', {
			method: 'POST',
			headers: { Authorization: 'Bearer fresh-launch-fixture' },
			credentials: 'omit'
		});
	} finally {
		vi.unstubAllGlobals();
		window.close();
	}
});
