import type { Change, Revision } from './api.ts';
import type { Status } from './status.ts';

/** Who made a revision, without the certificate's role. */
export function who(caller: string): string {
	if (caller === '') return 'Unknown';
	if (caller === 'system:autoscaler') return 'Autoscaler';
	if (caller.startsWith('system:') || caller.startsWith('kontiner:controller/')) return 'Kontiner';
	return caller.slice(caller.indexOf('/') + 1);
}

export function how(r: Pick<Revision, 'action' | 'rolledBackTo'>): string {
	if (r.action === 'rollback' && r.rolledBackTo) return `Rollback to ${r.rolledBackTo}`;
	const names: Record<string, string> = { apply: 'Apply', change: 'Change', restart: 'Restart', rollback: 'Rollback' };
	return names[r.action] ?? 'Unknown';
}

/** What a revision did to one member: "Workload web: image a:1 to a:2, env". */
export function describe(c: Change): string {
	const member = `${c.kind} ${c.name}`;
	if (c.change !== 'changed') return `${member} ${c.change}`;
	const again = ' (maybe the same again)';
	if (c.fields.length === 0) return `${member} changed${c.maybe ? again : ''}`;
	const names: Record<string, string> = { configContents: 'contents of its Configs', secretContents: 'contents of its Secrets' };
	const fields = c.fields.map((f) => {
		const name = names[f.name.replace(/^job\./, '')] ?? f.name;
		return f.from || f.to ? `${name} ${f.from || 'none'} to ${f.to || 'none'}` : name + (f.maybe ? again : '');
	});
	return `${member}: ${fields.join(', ')}`;
}

/** The path of the page that compares two revisions, in either order. */
export function comparePath(box: string, a: number, b: number): string {
	return `/boxes/${box}/history/compare?from=${Math.min(a, b)}&to=${Math.max(a, b)}`;
}

/** The result of a revision's rollout. */
export function result(phase: string): Status {
	if (phase === '') return { label: 'Unknown', tone: 'busy' };
	const tones: Record<string, Status['tone']> = { Succeeded: 'good', Failed: 'bad' };
	return { label: ['Succeeded', 'Failed', 'Aborted'].includes(phase) ? phase : 'In progress', tone: tones[phase] ?? 'busy' };
}
