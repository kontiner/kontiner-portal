import { expect, it } from 'vitest';
import { boxStatus } from './status.ts';

it.each([
	[2, 2, 'Succeeded', 'Ready'],
	[2, 1, 'Succeeded', 'Not ready'],
	[2, 1, 'Running', 'In progress'],
	[2, 2, 'Failed', 'Last change failed'],
	[2, 0, 'Failed', 'Not ready'],
	[2, 2, 'Aborted', 'Last change aborted'],
	[0, 0, 'Succeeded', 'No instances'],
	[1, 1, '', 'Ready']
])('%i instances, %i ready, %s: %s', (instances, ready, lastOperationPhase, want) =>
	expect(boxStatus({ instances, ready, lastOperationPhase }).label).toBe(want)
);
