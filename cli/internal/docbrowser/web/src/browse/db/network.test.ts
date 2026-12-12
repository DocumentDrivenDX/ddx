import { expect, it, vi } from 'vitest';
import { RequestTimeoutError, withRequestTimeout } from './network';

it('allows a large refresh to finish and bounds a frozen request', async () => {
	vi.useFakeTimers();
	try {
		const large = withRequestTimeout(
			() => new Promise((resolve) => setTimeout(() => resolve('ready'), 12_300))
		);
		await vi.advanceTimersByTimeAsync(12_300);
		await expect(large).resolves.toBe('ready');

		const frozen = withRequestTimeout((signal) => {
			return new Promise((_, reject) => {
				signal.addEventListener('abort', () => reject(signal.reason), { once: true });
			});
		});
		const result = expect(frozen).rejects.toBeInstanceOf(RequestTimeoutError);
		await vi.advanceTimersByTimeAsync(60_000);
		await result;
	} finally {
		vi.useRealTimers();
	}
});
