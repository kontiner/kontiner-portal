import type { WorkloadDetail } from './api.ts';

type Scales = Pick<WorkloadDetail, 'scaling' | 'autoscaler'>;

const percent = (n: number) => `${Math.round(n * 100)}%`;

/** How the replicas change: "2 to 6 replicas, to use 70% of the CPU request (now 45%)", or '' when it is not known. */
export function formatScaling(w: Scales): string {
	const a = w.autoscaler;
	if (a) return `${a.min} to ${a.max} replicas, to use ${percent(a.target)} of the CPU request${a.now === undefined ? '' : ` (now ${percent(a.now)})`}`;
	if (w.scaling === 'horizontal') return 'By its CPU use';
	return w.scaling ? 'Fixed number of replicas' : '';
}

/** What the user should know before a change of the replicas, or ''. */
export function scalingNote(w: Scales, replicas: number | null): string {
	const a = w.autoscaler;
	if (a && replicas === 0) return 'The Autoscaler leaves it stopped until you give it replicas again.';
	if (a) return `An Autoscaler keeps this from ${a.min} to ${a.max} by the CPU use, so it can change the number again.`;
	if (w.scaling === 'horizontal') return 'This workload scales by its CPU use, so Kontiner can change the number again.';
	return w.scaling ? '' : 'If this workload scales by its CPU use, Kontiner can change the number again.';
}
