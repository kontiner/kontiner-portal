import type { Migration, MigrationPlan } from './api.ts';
import { formatBytes } from './units.ts';

/** What a migration does now. */
export function migrationStep(m: Pick<Migration, 'stage' | 'instance' | 'newInstance' | 'from' | 'to' | 'attempt'>): string {
	const again = m.attempt > 1 ? ` (attempt ${m.attempt})` : '';
	const all: Record<string, string> = {
		check: `Checking the volumes and ${m.to}. The instance still runs.`,
		stop: `Stopping the instance on ${m.from}.`,
		copy: `Copying the volumes to ${m.to}${again}. The instance is down.`,
		install: `${m.to} takes the volumes. The instance is down.`,
		start: `Starting the new instance on ${m.to}.`,
		commit: 'The new instance is ready.',
		confirm: `The new instance is ready. ${m.to} takes over the volumes.`,
		retire: `The new instance is ready. The old one stops on ${m.from}.`,
		undo: `Going back: ${m.from} keeps the volumes as they were.`,
		restart: `Going back: starting the instance on ${m.from} again.`
	};
	return all[m.stage] ?? 'In progress.';
}

/** Whether it can still be taken back. The master decides. */
export const canAbort = (m: Pick<Migration, 'done' | 'phase' | 'stage'>) =>
	!m.done && m.phase !== 'Aborting' && ['check', 'stop', 'copy', 'install', 'start'].includes(m.stage);

/** How much of a volume is on the other node, for a bar from 0 to 1. A size is only about right, so it is full only once verified. */
export function volumeProgress(v: Migration['volumes'][number]): { part: number; text: string } {
	if (v.verified) return { part: 1, text: 'copied and verified' };
	if (!v.sentBytes) return { part: 0, text: v.sizeBytes ? `about ${formatBytes(v.sizeBytes)}` : 'waiting' };
	const part = v.sizeBytes ? Math.min(v.sentBytes / v.sizeBytes, 0.99) : 0;
	return { part, text: v.sizeBytes ? `${formatBytes(v.sentBytes)} of about ${formatBytes(v.sizeBytes)}` : formatBytes(v.sentBytes) };
}

/** The volumes with a limit of their own, which stays behind. */
export const limitedVolumes = (p: Pick<MigrationPlan, 'volumes'>) =>
	p.volumes.flatMap((v) => (v.limitBytes === undefined ? [] : [`${v.name} (${formatBytes(v.limitBytes)})`]));
