import { expect, it } from 'vitest';
import type { Box } from './api.ts';
import { nextOrder, sortBoxes, type BoxColumn } from './sort.ts';

const box = (name: string, x: Partial<Box> = {}): Box => ({
	name,
	revision: 1,
	lastSucceededRevision: 1,
	lastOperationPhase: 'Succeeded',
	instances: 1,
	ready: 1,
	updatedAt: '2026-12-29T08:00:00Z',
	cpu: { partial: false },
	memory: { partial: false },
	...x
});
const used = (n?: number) => ({ used: n, partial: false });
const names = (boxes: Box[], column: BoxColumn, down = false) => sortBoxes(boxes, { column, down }).map((b) => b.name).join(' ');

it.each<[BoxColumn, Box[], string, string]>([
	['name', [box('b'), box('c'), box('a')], 'a b c', 'c b a'],
	['status', [box('a', { ready: 0 }), box('b'), box('c', { lastOperationPhase: 'Running' })], 'c a b', 'b a c'],
	['ready', [box('a', { ready: 10, instances: 10 }), box('b', { ready: 9, instances: 9 }), box('c', { ready: 0, instances: 0 })], 'c b a', 'a b c'],
	['revision', [box('a', { revision: 10 }), box('b', { revision: 9 }), box('c', { revision: 100 })], 'b a c', 'c a b'],
	// 900 MiB is less than 1 GiB, and nothing used is less than unknown.
	['memory', [box('a', { memory: used(2 ** 30) }), box('b', { memory: used(900 * 2 ** 20) }), box('c', { memory: used() }), box('d', { memory: used(0) })], 'd b a c', 'a b d c'],
	['cpu', [box('a', { cpu: used() }), box('b', { cpu: used(0.004) }), box('c', { cpu: used(12) }), box('d', { cpu: used(2) }), box('e', { cpu: used() })], 'b d c a e', 'c d b a e'],
	// The same moment can be written in another time zone.
	[
		'updated',
		[box('a', { updatedAt: '2026-12-29T10:00:00+07:00' }), box('b', { updatedAt: '2026-12-29T04:00:00Z' }), box('c', { updatedAt: '0001-01-01T00:00:00Z' }), box('d', { updatedAt: '' })],
		'a b c d',
		'b a c d'
	]
])('sorts by %s', (column, boxes, up, down) => {
	expect(names(boxes, column)).toBe(up);
	expect(names(boxes, column, true)).toBe(down);
});

it('puts equal Boxes in the order of their names, both ways', () => {
	const boxes = [box('c'), box('a'), box('b', { revision: 2 })];
	expect(names(boxes, 'revision')).toBe('a c b');
	expect(names(boxes, 'revision', true)).toBe('b a c');
	expect(boxes[0].name).toBe('c'); // the list itself stays as it is
});

it('sorts up first, and down on the second click', () => {
	const first = nextOrder({ column: 'name', down: false }, 'cpu');
	expect(first).toEqual({ column: 'cpu', down: false });
	expect(nextOrder(first, 'cpu')).toEqual({ column: 'cpu', down: true });
	expect(nextOrder({ column: 'cpu', down: true }, 'cpu')).toEqual({ column: 'cpu', down: false });
	expect(nextOrder({ column: 'cpu', down: true }, 'name')).toEqual({ column: 'name', down: false });
});
