import { expect, it } from 'vitest';
import { nextOrder } from './sort.ts';

it('sorts up first, and down on the second click', () => {
	const first = nextOrder({ column: 'name', down: false }, 'cpu');
	expect(first).toEqual({ column: 'cpu', down: false });
	expect(nextOrder(first, 'cpu')).toEqual({ column: 'cpu', down: true });
	expect(nextOrder({ column: 'cpu', down: true }, 'cpu')).toEqual({ column: 'cpu', down: false });
});
