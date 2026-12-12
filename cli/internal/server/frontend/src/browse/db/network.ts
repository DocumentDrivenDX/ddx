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
