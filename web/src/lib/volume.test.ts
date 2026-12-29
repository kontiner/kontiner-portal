import { expect, test } from 'vitest';
import type { Node } from './api.ts';
import { namePattern, unfit } from './volume.ts';

const node = (x: Partial<Node> = {}): Node => ({
	name: 'w1', arch: 'amd64', ready: true, cordoned: false, draining: false, fenced: false, diskPressure: false, agentVersion: '1',
	cpu: { partial: false, allocatable: 1 }, memory: { partial: false, allocatable: 1 }, disk: { free: 2 ** 30 }, ...x
});

test('where a new volume can go', () => {
	expect(unfit(node())).toBe('');
	expect(unfit(node(), 2 ** 30)).toBe('');
	expect(unfit(node(), 2 ** 30 + 1)).toBe('only 1 GiB free');
	expect(unfit(node({ ready: false }))).toBe('not ready');
	expect(unfit(node({ cordoned: true, draining: true }))).toBe('draining');
	expect(unfit(node({ cordoned: true }))).toBe('cordoned');
	expect(unfit(node({ diskPressure: true }))).toBe('disk almost full');
	expect(unfit(node({ disk: {} }))).toBe('free disk unknown');
	expect(unfit(node({ disk: { free: 0 } }), 1)).toBe('only 0 B free');
});

test('names, as a browser reads the pattern', () => {
	const ok = new RegExp(`^(?:${namePattern})$`, 'v');
	for (const name of ['a', 'shop-data', '1', 'a'.repeat(63)]) expect(ok.test(name), name).toBe(true);
	for (const name of ['', '-a', 'a-', 'A', 'a.b', 'a b', 'a'.repeat(64)]) expect(ok.test(name), name).toBe(false);
});
