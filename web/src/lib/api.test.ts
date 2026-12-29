import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { getSession, listBoxes, onSignedOut, usagePath } from './api.ts';

const user = { name: 'nadia', role: 'viewer', boxes: null, mustChangePassword: false };
const ended = vi.fn();
let calls: string[];

/** Answers by "METHOD path"; a list is used up one answer at a time. */
function portal(answers: Record<string, [number, unknown][]>) {
	vi.stubGlobal('fetch', async (path: string, init: RequestInit) => {
		const key = `${init.method} ${path}`;
		calls.push(key);
		const [status, body] = answers[key].length > 1 ? answers[key].shift()! : answers[key][0];
		return new Response(JSON.stringify(body), { status });
	});
}

const noSession: [number, unknown] = [401, { error: { code: 'no_session', message: 'Sign in again.' } }];

beforeEach(() => {
	calls = [];
	ended.mockReset();
	onSignedOut(ended);
});
afterEach(() => vi.unstubAllGlobals());

it('refreshes an expired access token once for calls at the same moment', async () => {
	portal({
		'GET /api/boxes': [noSession, noSession, [200, { items: [] }]],
		'POST /api/session/refresh': [[200, user]]
	});
	expect(await Promise.all([listBoxes(), listBoxes()])).toEqual([{ items: [] }, { items: [] }]);
	expect(calls.filter((c) => c.startsWith('POST'))).toHaveLength(1);
	expect(ended).not.toHaveBeenCalled();
});

it('signs out when the session has ended, and does not try again', async () => {
	portal({ 'GET /api/boxes': [noSession], 'POST /api/session/refresh': [noSession] });
	await expect(listBoxes()).rejects.toThrow('Sign in again.');
	expect(ended).toHaveBeenCalledOnce();
	expect(calls).toHaveLength(2);
});

it('keeps the session when the refresh fails for another reason', async () => {
	portal({
		'GET /api/boxes': [noSession],
		'POST /api/session/refresh': [[500, { error: { code: 'internal', message: 'Broken.' } }]]
	});
	await expect(listBoxes()).rejects.toThrow('Broken.');
	expect(ended).not.toHaveBeenCalled();
});

it('knows when nobody is signed in', async () => {
	portal({ 'GET /api/session': [noSession], 'POST /api/session/refresh': [noSession] });
	expect(await getSession()).toBeNull();
});

it('asks for one page of the Boxes', async () => {
	const path = 'GET /api/boxes?search=a%26b&sort=cpu&down=true&page=3';
	portal({ [path]: [[200, { items: [] }]], 'GET /api/boxes?sort=name': [[200, { items: [] }]] });
	await listBoxes({ search: 'a&b', order: { column: 'cpu', down: true }, page: 3 });
	await listBoxes({ search: '', order: { column: 'name', down: false }, page: 1 });
	expect(calls).toEqual([path, 'GET /api/boxes?sort=name']);
});

it('asks for the usage of one thing', () => {
	expect(usagePath({ node: 'w1' })).toBe('/api/nodes/w1/usage');
	expect(usagePath({ box: 'shop' })).toBe('/api/boxes/shop/usage');
	expect(usagePath({ box: 'shop', workload: 'web' })).toBe('/api/boxes/shop/workloads/web/usage');
	expect(usagePath({ box: 'shop', volume: 'data' })).toBe('/api/boxes/shop/volumes/data/usage');
	expect(usagePath({ box: 'shop', instance: '../a?b' })).toBe('/api/boxes/shop/instances/..%2Fa%3Fb/usage');
});
