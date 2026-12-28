import type { DrainInstance, DrainPreview, DrainWorkload } from './api.ts';
import type { Status } from './status.ts';

/** What a drain does to an instance. */
export function drainOutcome(i: Pick<DrainInstance, 'outcome'>): Status {
	const all: Record<DrainInstance['outcome'], Status> = {
		moves: { label: 'Moves', tone: 'good' },
		stays: { label: 'Stays', tone: 'busy' },
		stops: { label: 'Stops, not replaced', tone: 'bad' },
		finishes: { label: 'Runs to its end', tone: 'busy' }
	};
	return all[i.outcome] ?? { label: i.outcome, tone: 'busy' };
}

/** Ready instances: now, the fewest meanwhile, and in the end. */
export function readyPath(w: Pick<DrainWorkload, 'ready' | 'minReady' | 'readyAfter'>): string {
	const steps = [w.ready, w.minReady, w.readyAfter];
	return steps.filter((n, i) => i === 0 || n !== steps[i - 1]).join(' → ');
}

export function drainSummary(p: Pick<DrainPreview, 'node' | 'workloads'>): { text: string; downtime: string[]; lost: string[] } {
	const count = { moves: 0, stays: 0, stops: 0, finishes: 0 };
	// Of other nodes only when a rollout that was left over replaces them too.
	for (const w of p.workloads) for (const i of w.instances) if (i.outcome in count) count[i.outcome]++;
	const n = (k: number, one: string, more: string) => (k ? [`${k} ${k === 1 ? one : more}`] : []);
	const parts = [
		...n(count.moves, 'instance moves', 'instances move'),
		...n(count.stays, 'stays', 'stay'),
		...n(count.stops, 'stops without a replacement', 'stop without a replacement'),
		...n(count.finishes, 'CronJob run ends by itself', 'CronJob runs end by themselves')
	];
	const names = (ws: DrainWorkload[]) => ws.map((w) => `${w.box}/${w.workload}`);
	return {
		text: parts.length ? `${parts.join(', ')}.` : 'No instance has to move.',
		downtime: names(p.workloads.filter((w) => w.downtime)),
		lost: names(p.workloads.filter((w) => w.downtime && w.readyAfter === 0))
	};
}
