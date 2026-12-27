/** One row of GET /api/boxes. */
export interface Box {
	name: string;
	revision: number;
	/** 0: no revision has rolled out completely yet. */
	lastSucceededRevision: number;
	/** '' when unknown. */
	lastOperationPhase: string;
	instances: number;
	ready: number;
	updatedAt: string;
}

/** An answer from the portal that is not a success, or no answer at all. */
export class ApiError extends Error {
	constructor(
		readonly code: string,
		message: string
	) {
		super(message);
	}
}

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
	let res: Response;
	try {
		res = await fetch(path, { signal, headers: { Accept: 'application/json' } });
	} catch (err) {
		if (signal?.aborted) throw err;
		throw new ApiError('portal_unreachable', 'The portal does not answer.');
	}
	const body = await res.json().catch(() => null);
	if (!res.ok || body === null) {
		throw new ApiError(
			body?.error?.code ?? 'unknown',
			body?.error?.message ?? `The portal answered with status ${res.status}.`
		);
	}
	return body as T;
}

export async function listBoxes(signal?: AbortSignal): Promise<Box[]> {
	return (await getJSON<{ items: Box[] }>('/api/boxes', signal)).items;
}
