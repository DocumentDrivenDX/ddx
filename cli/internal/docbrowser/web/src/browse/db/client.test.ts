import { expect, it, vi } from 'vitest';
import { openCopyWorker } from './client';

it('discards a failed worker so the caller can retry the first copy', async () => {
	const workers: TestWorker[] = [];
	class TestWorker {
		onerror?: () => void;
		onmessage?: (event: unknown) => void;
		terminate = vi.fn();
		postMessage = vi.fn();
		constructor() {
			workers.push(this);
		}
	}
	vi.stubGlobal('Worker', TestWorker);
	try {
		let copy: ReturnType<typeof openCopyWorker> | undefined;
		const load = () => (copy ??= openCopyWorker(() => (copy = undefined))).sync('token');
		const first = load();
		workers[0].onerror?.();
		await expect(first).rejects.toThrow('worker stopped');
		expect(workers[0].terminate).toHaveBeenCalledOnce();

		const second = load();
		expect(workers).toHaveLength(2);
		workers[1].onmessage?.({ data: { id: 1, value: { reset: true } } });
		await expect(second).resolves.toMatchObject({ reset: true });
	} finally {
		vi.unstubAllGlobals();
	}
});
