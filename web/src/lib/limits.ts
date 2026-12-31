import type { Limits, LimitsDetail } from './api.ts';
import { formatBytes, formatCores, formatUsedCores } from './units.ts';

const MiB = 2 ** 20;

/** The fields of the form: cores and MiB. Empty is no limit. */
export interface Fields {
	cpuRequest: number | null;
	cpuLimit: number | null;
	memoryRequest: number | null;
	memoryLimit: number | null;
	pids: number | null;
}

export const toFields = (l: Limits): Fields => ({
	cpuRequest: l.cpuRequest / 1000,
	cpuLimit: l.cpuLimit ? l.cpuLimit / 1000 : null,
	memoryRequest: l.memoryRequest / MiB,
	memoryLimit: l.memoryLimit ? l.memoryLimit / MiB : null,
	pids: l.pids || null
});

export const toLimits = (f: Fields): Limits => ({
	cpuRequest: Math.round((f.cpuRequest ?? 0) * 1000),
	cpuLimit: Math.round((f.cpuLimit ?? 0) * 1000),
	memoryRequest: Math.round((f.memoryRequest ?? 0) * MiB),
	memoryLimit: Math.round((f.memoryLimit ?? 0) * MiB),
	pids: f.pids ?? 0
});

/** What is wrong with the fields, or ''. The server checks it again. */
export function problem(f: Fields): string {
	const l = toLimits(f);
	if (l.cpuRequest < 1 || l.memoryRequest < 1) return 'Give a CPU request and a RAM request.';
	// A field with 0 is not an empty one.
	if ((f.cpuLimit !== null && l.cpuLimit < l.cpuRequest) || (f.memoryLimit !== null && l.memoryLimit < l.memoryRequest))
		return 'A limit must not be below its request.';
	if (f.pids !== null && (f.pids < 1 || !Number.isInteger(f.pids))) return 'The process limit must be a whole number from 1.';
	return '';
}

const rows = [
	['cpuRequest', 'CPU request'],
	['cpuLimit', 'CPU limit'],
	['memoryRequest', 'RAM request'],
	['memoryLimit', 'RAM limit'],
	['pids', 'Process limit']
] as const;

function show(key: keyof Limits, n: number): string {
	if (n === 0) return 'none';
	if (key === 'pids') return String(n);
	return key.startsWith('cpu') ? formatCores(n) : formatBytes(n);
}

/** What changes, per replica, as "none" and "0.5". */
export const changes = (from: Limits, to: Limits) =>
	rows.filter(([key]) => from[key] !== to[key]).map(([key, name]) => ({ name, from: show(key, from[key]), to: show(key, to[key]) }));

/** The total of all replicas: "CPU 0.4 requested, no limit". */
export function total(l: Limits, replicas: number): string[] {
	// Without a RAM limit, the request is the most that an instance may use.
	const memory = l.memoryLimit || l.memoryRequest;
	return [
		`CPU ${formatCores(l.cpuRequest * replicas)} requested, ${l.cpuLimit ? `limit ${formatCores(l.cpuLimit * replicas)}` : 'no limit'}`,
		`RAM ${formatBytes(l.memoryRequest * replicas)} requested, limit ${formatBytes(memory * replicas)}`
	];
}

/** What an instance uses at most: "CPU 0.25, RAM 64 MiB". */
export const formatMost = (u: LimitsDetail['used']) =>
	`CPU ${u.cpu === undefined ? 'unknown' : formatUsedCores(u.cpu)}, RAM ${u.memory === undefined ? 'unknown' : formatBytes(u.memory)}`;

/** What the user should know before the change. */
export function warnings(now: LimitsDetail, to: Limits): string[] {
	const out: string[] = [];
	const cap = to.memoryLimit || to.memoryRequest;
	const { memory: used = 0 } = now.used;
	const { memory: peak = 0 } = now.peak;
	if (cap < used) out.push(`An instance uses ${formatBytes(used)} of RAM now, more than the ${formatBytes(cap)} that it may use. It will be killed.`);
	else if (cap < peak) out.push(`An instance used ${formatBytes(peak)} of RAM in the past 7 days, more than the ${formatBytes(cap)} that it may use. It can be killed.`);
	if (now.volumes && now.replicas > 0) out.push('This workload has volumes: an instance stops before the new one starts, so it is down for a moment.');
	if (to.cpuRequest !== now.cpuRequest) {
		if (now.scaling === 'horizontal') out.push('This workload scales by its CPU use relative to the CPU request, so another request changes when it scales.');
		else if (now.scaling === '') out.push('If this workload scales by its CPU use, another CPU request changes when it scales.');
	}
	return out;
}

/** What is set: "CPU request 0.12, RAM request 120 MiB, RAM limit 120 MiB". */
export const formatLimits = (l: Limits) =>
	rows.filter(([key]) => key !== 'pids' && l[key]).map(([key, name]) => `${name} ${show(key, l[key])}`).join(', ');

function memoryQuantity(bytes: number): string {
	for (const [size, unit] of [[2 ** 30, 'Gi'], [MiB, 'Mi'], [2 ** 10, 'Ki']] as const) if (bytes % size === 0) return bytes / size + unit;
	return String(bytes);
}

/** The resources for the manifest. */
export function yaml(l: Limits): string {
	const limits = [
		l.cpuLimit && `cpu: ${l.cpuLimit}m`,
		l.memoryLimit && `memory: ${memoryQuantity(l.memoryLimit)}`,
		l.pids && `pids: ${l.pids}`
	].filter(Boolean);
	return `spec:
  resources:
    requests:
      cpu: ${l.cpuRequest}m
      memory: ${memoryQuantity(l.memoryRequest)}${limits.length ? `\n    limits:\n      ${limits.join('\n      ')}` : ''}`;
}
