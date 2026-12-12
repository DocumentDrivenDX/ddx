import type { Command, CopyMethods } from './copy.worker';
import type { Key } from './queries';
import { RequestError, RequestTimeoutError } from './network';
import { CopyStorageError } from './storage';

type WorkerResult = {
	id: number;
	value?: unknown;
	error?: { message: string; status?: number; name: string };
};

export function openCopyWorker(onStopped: () => void): CopyMethods & { close: () => void } {
	const worker = new Worker(new URL('./copy.worker.ts', import.meta.url), { type: 'module' });
	let sequence = 0;
	const pending = new Map<
		number,
		{ resolve: (value: unknown) => void; reject: (reason: Error) => void }
	>();
	let dead = false;
	worker.onmessage = ({ data }: MessageEvent<WorkerResult>) => {
		const request = pending.get(data.id);
		if (!request) return;
		pending.delete(data.id);
		if (data.error) {
			const { status, name, message } = data.error;
			request.reject(
				status !== undefined
					? new RequestError(status, message)
					: name === 'TypeError'
						? new TypeError(message)
						: name === 'RequestTimeoutError'
							? new RequestTimeoutError(message)
							: name === 'CopyStorageError'
								? new CopyStorageError(message)
								: new Error(message)
			);
		} else request.resolve(data.value);
	};
	const close = () => {
		if (dead) return;
		dead = true;
		worker.terminate();
		onStopped();
		for (const request of pending.values())
			request.reject(new Error('The document copy worker stopped'));
		pending.clear();
	};
	worker.onerror = close;
	function call<M extends keyof CopyMethods>(
		command: Command & { method: M }
	): ReturnType<CopyMethods[M]> {
		return new Promise<unknown>((resolve, reject) => {
			if (dead) return reject(new Error('The document copy worker stopped'));
			const id = ++sequence;
			pending.set(id, { resolve, reject });
			worker.postMessage({ id, ...command });
		}) as ReturnType<CopyMethods[M]>;
	}
	return {
		close,
		restore: () => call({ method: 'restore' }),
		sync: (argument: string, save?: boolean) => call({ method: 'sync', argument, save }),
		list: () => call({ method: 'list' }),
		document: (argument: Key) => call({ method: 'document', argument }),
		search: (argument: string) => call({ method: 'search', argument })
	};
}
