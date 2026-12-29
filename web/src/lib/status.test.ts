import { expect, it } from 'vitest';
import { boxStatus, eventStatus, instanceStatus, lastRunStatus, nodeStatus, volumeStatus, workloadStatus } from './status.ts';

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

it.each([
	[2, 2, 'Ready'],
	[2, 3, 'Ready'],
	[2, 1, 'Not ready'],
	[0, 0, 'Scaled to 0']
])('%i wanted, %i ready: %s', (replicas, ready, want) =>
	expect(workloadStatus({ replicas, ready }).label).toBe(want)
);

it.each([
	['Running', true, false, 'Ready', 'good'],
	['Running', false, false, 'Not ready', 'busy'],
	['Failed', false, false, 'Failed', 'bad'],
	['Assigned', false, false, 'Assigned', 'busy'],
	['Running', true, true, 'Stopping', 'busy']
])('%s, ready %s, stopping %s: %s', (phase, ready, stopping, label, tone) =>
	expect(instanceStatus({ phase, ready, stopping })).toEqual({ label, tone })
);

it.each([
	['Succeeded', 'good'],
	['Failed', 'bad'],
	['Running', 'busy'],
	['Skipped', 'busy']
])('last run %s is %s', (phase, tone) =>
	expect(lastRunStatus({ phase })).toEqual({ label: phase, tone })
);

it.each([
	['Ready', 'good'],
	['Creating', 'busy'],
	['Missing', 'bad']
])('volume %s is %s', (status, tone) => expect(volumeStatus({ status }).tone).toBe(tone));

it.each([
	[{}, 'Ready', 'good'],
	[{ cordoned: true, draining: true }, 'Ready, draining, cordoned', 'busy'],
	[{ diskPressure: true }, 'Ready, disk almost full', 'bad'],
	[{ ready: false, fenced: true }, 'Not ready, fenced', 'bad']
])('node %j: %s', (node, label, tone) => {
	const base = { ready: true, fenced: false, draining: false, cordoned: false, diskPressure: false };
	expect(nodeStatus({ ...base, ...node })).toEqual({ label, tone });
});

it('names the events of a Box', () => {
	expect(['Succeeded', 'Failed', 'OutOfMemory', 'Progress', ''].map((type) => eventStatus({ type }))).toEqual([
		{ label: 'Succeeded', tone: 'good' },
		{ label: 'Failed', tone: 'bad' },
		{ label: 'Out of memory', tone: 'bad' },
		{ label: 'Progress', tone: 'busy' },
		{ label: 'Event', tone: 'busy' }
	]);
});
