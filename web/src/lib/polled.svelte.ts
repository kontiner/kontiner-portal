import { ApiError } from './api.ts';

const every = 5000;

/** Data that is loaded again every few seconds while the page is visible. */
export class Polled<T> {
	/** The last answer; it stays while the portal or the cluster is down. */
	data = $state<T>();
	problem = $state('');
	/** When data was loaded. */
	loadedAt = $state('');
	now = $state(Date.now());
	#get: (signal?: AbortSignal) => Promise<T>;

	constructor(get: (signal?: AbortSignal) => Promise<T>) {
		this.#get = get;
	}

	async load(signal?: AbortSignal) {
		try {
			const data = await this.#get(signal);
			if (signal?.aborted) return;
			this.data = data;
			this.loadedAt = new Date().toISOString();
			this.problem = '';
		} catch (err) {
			if (signal?.aborted) return;
			// It is gone, or this user may no longer see it.
			if (err instanceof ApiError && ['not_found', 'forbidden'].includes(err.code)) {
				this.data = undefined;
			}
			this.problem = err instanceof Error ? err.message : 'Something went wrong.';
		}
		this.now = Date.now();
	}

	/** Loads now and then regularly, until the returned function is called. */
	start(): () => void {
		const stop = new AbortController();
		let timer: ReturnType<typeof setTimeout>;
		// The next request starts only after the last one ended.
		const loop = async () => {
			if (!document.hidden) await this.load(stop.signal);
			if (!stop.signal.aborted) timer = setTimeout(loop, every);
		};
		loop();
		return () => {
			stop.abort();
			clearTimeout(timer);
		};
	}
}
