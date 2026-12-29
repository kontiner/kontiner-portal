import { ApiError } from './api.ts';

/** Data that is loaded again every few seconds while the page is visible. */
export class Polled<T> {
	/** The last answer; it stays while the portal or the cluster is down. */
	data = $state<T>();
	problem = $state('');
	/** What was asked for is gone, or this user may no longer see it. */
	gone = $state(false);
	/** When data was loaded. */
	loadedAt = $state('');
	now = $state(Date.now());
	#get: (signal?: AbortSignal) => Promise<T>;
	#every: number | (() => number);
	#latest = 0;

	/** every is the pause between two loads, in milliseconds, or gives it after each. */
	constructor(get: (signal?: AbortSignal) => Promise<T>, every: number | (() => number) = 5000) {
		this.#get = get;
		this.#every = every;
	}

	async load(signal?: AbortSignal) {
		// Only the last request counts: another may have been for another page.
		const request = ++this.#latest;
		const late = () => signal?.aborted || request !== this.#latest;
		try {
			const data = await this.#get(signal);
			if (late()) return;
			this.data = data;
			this.loadedAt = new Date().toISOString();
			this.problem = '';
			this.gone = false;
		} catch (err) {
			if (late()) return;
			this.gone = err instanceof ApiError && ['not_found', 'forbidden'].includes(err.code);
			if (this.gone) this.data = undefined;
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
			if (!stop.signal.aborted) timer = setTimeout(loop, typeof this.#every === 'number' ? this.#every : this.#every());
		};
		loop();
		return () => {
			stop.abort();
			clearTimeout(timer);
		};
	}
}
