import { expect, it } from 'vitest';
import { ApiError } from './api.ts';
import { Polled } from './polled.svelte.ts';

/** Loads once, then fails with code. */
async function afterFailure(code: string) {
	let fail = false;
	const p = new Polled(async () => {
		if (fail) throw new ApiError(code, 'Problem.');
		return 'data';
	});
	await p.load();
	fail = true;
	await p.load();
	expect(p.problem).toBe('Problem.');
	expect(p.gone).toBe(p.data === undefined);
	return p.data;
}

it('keeps the last data while the cluster is down', async () =>
	expect(await afterFailure('cluster_unreachable')).toBe('data'));

it.each(['not_found', 'forbidden'])('drops data that is gone or not allowed: %s', async (code) =>
	expect(await afterFailure(code)).toBeUndefined());

it('ignores an answer that comes after the page has moved on', async () => {
	const p = new Polled(async () => 'late');
	const stop = new AbortController();
	const loading = p.load(stop.signal);
	stop.abort();
	await loading;
	expect(p.data).toBeUndefined();
});

it('ignores an answer to an earlier request that comes last', async () => {
	const answers: ((data: string) => void)[] = [];
	const p = new Polled(() => new Promise<string>((resolve) => answers.push(resolve)));
	const loads = [p.load(), p.load()];
	answers[1]('page 2');
	answers[0]('page 1');
	await Promise.all(loads);
	expect(p.data).toBe('page 2');
});
