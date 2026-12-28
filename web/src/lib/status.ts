import type { Box } from './api.ts';

export type Tone = 'good' | 'busy' | 'bad';

export interface Status {
	label: string;
	tone: Tone;
}

/**
 * What to say about a Box. Missing instances matter more than the last
 * rollout: after a failed one, the earlier revision keeps running.
 */
export function boxStatus(
	b: Pick<Box, 'instances' | 'ready' | 'lastOperationPhase'>
): Status {
	const ended = ['Succeeded', 'Failed', 'Aborted', ''].includes(b.lastOperationPhase);
	if (!ended) return { label: 'In progress', tone: 'busy' };
	if (b.ready < b.instances) return { label: 'Not ready', tone: 'bad' };
	if (b.lastOperationPhase === 'Failed') return { label: 'Last change failed', tone: 'bad' };
	if (b.lastOperationPhase === 'Aborted') return { label: 'Last change aborted', tone: 'busy' };
	if (b.instances === 0) return { label: 'No instances', tone: 'busy' };
	return { label: 'Ready', tone: 'good' };
}
