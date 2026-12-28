import { expect, test } from 'vitest';
import type { DrainInstance, DrainWorkload } from './api.ts';
import { drainOutcome, drainSummary, readyPath } from './drain.ts';

const w = (workload: string, outcomes: DrainInstance['outcome'][], more: Partial<DrainWorkload> = {}): DrainWorkload => ({
	box: 'shop',
	workload,
	replicas: outcomes.length,
	instances: outcomes.map((outcome, i) => ({ id: `${workload}-${i}`, node: 'a', outcome })),
	ready: 1,
	minReady: 1,
	readyAfter: 1,
	downtime: false,
	...more
});

test('ready instances over time', () => {
	expect(readyPath({ ready: 2, minReady: 2, readyAfter: 2 })).toBe('2');
	expect(readyPath({ ready: 2, minReady: 1, readyAfter: 2 })).toBe('2 → 1 → 2');
	expect(readyPath({ ready: 1, minReady: 0, readyAfter: 0 })).toBe('1 → 0');
	expect(readyPath({ ready: 1, minReady: 1, readyAfter: 3 })).toBe('1 → 3');
});

test('summary', () => {
	expect(drainSummary({ node: 'a', workloads: [] })).toEqual({ text: 'No instance has to move.', downtime: [], lost: [] });
	const p = drainSummary({
		node: 'a',
		workloads: [w('web', ['moves', 'stays']), w('api', ['moves'], { downtime: true }), w('job', ['finishes']), w('gone', ['stops'], { downtime: true, readyAfter: 0 })]
	});
	expect(p.text).toBe('2 instances move, 1 stays, 1 stops without a replacement, 1 CronJob run ends by itself.');
	expect(p.downtime).toEqual(['shop/api', 'shop/gone']);
	expect(p.lost).toEqual(['shop/gone']);
});

test('outcomes', () => {
	expect(drainOutcome({ outcome: 'stops' }).tone).toBe('bad');
	expect(drainOutcome({ outcome: 'later' as never }).label).toBe('later');
});
