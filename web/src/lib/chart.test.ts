import { expect, it } from 'vitest';
import { linePath, ticks } from './chart.ts';

it.each([
	[0, [0, 0.01, 0.02, 0.03, 0.04]],
	[0.3, [0, 0.1, 0.2, 0.3]],
	[1.9, [0, 0.5, 1, 1.5, 2]],
	[37, [0, 10, 20, 30, 40]]
])('ticks for %d cores', (max, want) => expect(ticks(max, 'cpu')).toEqual(want));

it.each([
	[0, [0, 1, 2, 3, 4]],
	[200, [0, 64, 128, 192, 256]],
	[1025, [0, 512, 1024, 1536]],
	[3 * 1024, [0, 1024, 2048, 3072]]
])('ticks for %d MiB', (max, want) => expect(ticks(max * 2 ** 20, 'memory')).toEqual(want.map((n) => n * 2 ** 20)));

const path = (values: (number | null)[]) =>
	linePath(
		values,
		(i) => i,
		(v) => v
	);

it('draws 0 but not what is unknown', () => {
	expect(path([1, 0, null, null, 3, 4])).toBe('M0.0 1.0L1.0 0.0M4.0 3.0L5.0 4.0');
	expect(path([null, 2, null])).toBe('M1.0 2.0L1.0 2.0');
	expect(path([null, null])).toBe('');
});
