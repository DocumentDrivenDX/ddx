// The server allows 45 seconds for a refresh. Leave time for the response
// and allow a 6,000-document full copy to arrive on a busy host.
const requestTimeoutMs = 60_000;

export class RequestTimeoutError extends Error {}

export async function withRequestTimeout<T>(
	read: (signal: AbortSignal) => Promise<T>,
	cancel?: AbortSignal
): Promise<T> {
	const controller = new AbortController();
	const timer = setTimeout(() => controller.abort(), requestTimeoutMs);
	try {
		return await read(cancel ? AbortSignal.any([controller.signal, cancel]) : controller.signal);
	} catch (err) {
		if (controller.signal.aborted) throw new RequestTimeoutError('ddx took too long to respond.');
		throw err;
	} finally {
		clearTimeout(timer);
	}
}

export class RequestError extends Error {
	constructor(
		readonly status: number,
		message: string
	) {
		super(message);
	}
}

export async function post(path: string, credential: string, body?: unknown, signal?: AbortSignal) {
	const response = await fetch(path, {
		method: 'POST',
		credentials: 'omit',
		cache: 'no-store',
		headers: {
			Authorization: 'Bearer ' + credential,
			...(body ? { 'Content-Type': 'application/json' } : {})
		},
		body: body ? JSON.stringify(body) : undefined,
		...(signal ? { signal } : {})
	});
	if (!response.ok) {
		const problem = await response.json().catch(() => null);
		throw new RequestError(response.status, problem?.message ?? problem?.error ?? '');
	}
	return response;
}
