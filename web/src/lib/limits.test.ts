import { expect, it } from 'vitest';
import type { LimitsDetail } from './api.ts';
import { changes, formatLimits, formatMost, problem, toFields, toLimits, total, warnings, yaml } from './limits.ts';

const MiB = 2 ** 20;
const now: LimitsDetail = {
	cpuRequest: 100, cpuLimit: 0, memoryRequest: 64 * MiB, memoryLimit: 128 * MiB, pids: 0,
	revision: 4, replicas: 2, volumes: false, scaling: 'manual', used: { cpu: 0.05, memory: 40 * MiB }, peak: { cpu: 0.5, memory: 100 * MiB }
};
const plain = ({ cpuRequest, cpuLimit, memoryRequest, memoryLimit, pids }: LimitsDetail) => ({ cpuRequest, cpuLimit, memoryRequest, memoryLimit, pids });

it('keeps the limits through the form', () => {
	expect(toFields(now)).toEqual({ cpuRequest: 0.1, cpuLimit: null, memoryRequest: 64, memoryLimit: 128, pids: null });
	for (const l of [plain(now), { cpuRequest: 1, cpuLimit: 2, memoryRequest: 100_000_000, memoryLimit: 100_000_001, pids: 7 }]) expect(toLimits(toFields(l))).toEqual(l);
});

it('finds what is wrong', () => {
	const f = toFields(now);
	expect(problem(f)).toBe('');
	expect(problem({ ...f, cpuLimit: 0.1, memoryLimit: 64, pids: 1 })).toBe('');
	for (const bad of [{ cpuRequest: null }, { cpuRequest: 0 }, { cpuRequest: 0.0001 }, { memoryRequest: null }, { memoryRequest: -1 }]) expect(problem({ ...f, ...bad })).toContain('Give');
	for (const bad of [{ cpuLimit: 0.05 }, { cpuLimit: 0 }, { memoryLimit: 63 }, { memoryLimit: 0 }]) expect(problem({ ...f, ...bad })).toContain('below');
	for (const bad of [{ pids: 0 }, { pids: -1 }, { pids: 1.5 }]) expect(problem({ ...f, ...bad })).toContain('process');
});

it('says what changes', () => {
	expect(changes(now, now)).toEqual([]);
	expect(changes(now, { cpuRequest: 250, cpuLimit: 500, memoryRequest: 64 * MiB, memoryLimit: 0, pids: 128 })).toEqual([
		{ name: 'CPU request', from: '0.1', to: '0.25' },
		{ name: 'CPU limit', from: 'none', to: '0.5' },
		{ name: 'RAM limit', from: '128 MiB', to: 'none' },
		{ name: 'Process limit', from: 'none', to: '128' }
	]);
});

it('adds the replicas up', () => {
	expect(total(now, 2)).toEqual(['CPU 0.2 requested, no limit', 'RAM 128 MiB requested, limit 256 MiB']);
	expect(total({ ...now, cpuLimit: 500, memoryLimit: 0 }, 3)).toEqual(['CPU 0.3 requested, limit 1.5', 'RAM 192 MiB requested, limit 192 MiB']);
});

it('shows what is not known', () => {
	expect(formatMost(now.used)).toBe('CPU 0.05, RAM 40 MiB');
	expect(formatMost({ cpu: 0 })).toBe('CPU 0, RAM unknown');
});

it('warns', () => {
	const to = plain(now);
	expect(warnings(now, to)).toEqual([]);
	expect(warnings(now, { ...to, memoryRequest: 32 * MiB, memoryLimit: 39 * MiB })).toEqual([expect.stringContaining('uses 40 MiB of RAM now')]);
	expect(warnings(now, { ...to, memoryLimit: 99 * MiB })).toEqual([expect.stringContaining('used 100 MiB of RAM in the past 7 days')]);
	// Without a limit, the request is the cap.
	expect(warnings(now, { ...to, memoryLimit: 0 })).toEqual([expect.stringContaining('the 64 MiB')]);
	expect(warnings({ ...now, used: {}, peak: {} }, { ...to, memoryLimit: 0 })).toEqual([]);
	expect(warnings({ ...now, volumes: true }, to)).toEqual([expect.stringContaining('has volumes')]);
	expect(warnings({ ...now, volumes: true, replicas: 0 }, to)).toEqual([]);
	expect(warnings({ ...now, scaling: 'horizontal' }, to)).toEqual([]);
	expect(warnings({ ...now, scaling: 'horizontal' }, { ...to, cpuRequest: 50 })).toEqual([expect.stringContaining('scales by its CPU use')]);
	expect(warnings({ ...now, scaling: '' }, { ...to, cpuRequest: 50 })).toEqual([expect.stringContaining('If this workload scales')]);
	expect(warnings(now, { ...to, cpuRequest: 50 })).toEqual([]);
});

it('writes the manifest', () => {
	expect(yaml(now)).toBe('spec:\n  resources:\n    requests:\n      cpu: 100m\n      memory: 64Mi\n    limits:\n      memory: 128Mi');
	expect(yaml({ cpuRequest: 1500, cpuLimit: 0, memoryRequest: 100_000_000, memoryLimit: 0, pids: 0 })).toBe(
		'spec:\n  resources:\n    requests:\n      cpu: 1500m\n      memory: 100000000'
	);
	expect(yaml({ ...now, memoryRequest: 2 ** 30, memoryLimit: 2 ** 31, cpuLimit: 2000, pids: 64 })).toContain('limits:\n      cpu: 2000m\n      memory: 2Gi\n      pids: 64');
});

it('says what is recommended', () => {
	expect(formatLimits({ cpuRequest: 120, cpuLimit: 0, memoryRequest: 120 * MiB, memoryLimit: 120 * MiB, pids: 128 })).toBe('CPU request 0.12, RAM request 120 MiB, RAM limit 120 MiB');
});
