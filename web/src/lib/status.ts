import type { Box, BoxEvent, Instance, Node, Workload } from './api.ts';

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

/** The type of an event of a Box. */
export function eventStatus({ type }: Pick<BoxEvent, 'type'>): Status {
	if (type === 'OutOfMemory') return { label: 'Out of memory', tone: 'bad' };
	return { label: type || 'Event', tone: type === 'Succeeded' ? 'good' : type === 'Failed' ? 'bad' : 'busy' };
}

export function workloadStatus(w: Pick<Workload, 'replicas' | 'ready'>): Status {
	if (w.replicas === 0) return { label: 'Scaled to 0', tone: 'busy' };
	if (w.ready < w.replicas) return { label: 'Not ready', tone: 'bad' };
	return { label: 'Ready', tone: 'good' };
}

export function instanceStatus(i: Pick<Instance, 'phase' | 'ready' | 'stopping'>): Status {
	if (i.stopping) return { label: 'Stopping', tone: 'busy' };
	if (i.ready) return { label: 'Ready', tone: 'good' };
	return { label: i.phase === 'Running' ? 'Not ready' : i.phase, tone: i.phase === 'Failed' ? 'bad' : 'busy' };
}

/** The outcome of a CronJob's run. */
export function lastRunStatus(run: { phase: string }): Status {
	const tones: Record<string, Tone> = { Succeeded: 'good', Failed: 'bad' };
	return { label: run.phase, tone: tones[run.phase] ?? 'busy' };
}

export function volumeStatus(v: { status: string }): Status {
	const tones: Record<string, Tone> = { Ready: 'good', Missing: 'bad' };
	return { label: v.status, tone: tones[v.status] ?? 'busy' };
}

/** Like `kt get nodes`: Ready or Not ready, then what else holds. */
export function nodeStatus(
	n: Pick<Node, 'ready' | 'fenced' | 'draining' | 'cordoned' | 'diskPressure'>
): Status {
	const more = [
		n.fenced && 'fenced',
		n.draining && 'draining',
		n.cordoned && 'cordoned',
		n.diskPressure && 'disk almost full'
	].filter((x) => x !== false);
	return {
		label: [n.ready ? 'Ready' : 'Not ready', ...more].join(', '),
		tone: !n.ready || n.diskPressure ? 'bad' : more.length ? 'busy' : 'good'
	};
}
