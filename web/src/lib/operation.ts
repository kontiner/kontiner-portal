import { getOperation, type Operation } from './api.ts';
import { Polled } from './polled.svelte.ts';

/** Follows a change of a Box until it is done; start() begins. */
export function follow(box: string, id: string): Polled<Operation> {
	let last: Operation | undefined; // once done, it is not asked for again
	return new Polled(async (signal) => {
		if (!last?.done) last = await getOperation(box, id, signal);
		return last;
	}, 2000);
}
