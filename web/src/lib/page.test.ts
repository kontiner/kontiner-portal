import { expect, it } from 'vitest';
import { rangeOf } from './page.ts';

it.each([
	[1, 1, '1–1 of 1'],
	[50, 1, '1–50 of 50'],
	[51, 2, '51–51 of 51'],
	[10_000, 1, '1–50 of 10,000'],
	[10_000, 200, '9,951–10,000 of 10,000']
])('%i, page %i: %s', (total, page, want) => expect(rangeOf({ total, page, pageSize: 50 })).toBe(want));
