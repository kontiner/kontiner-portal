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
	const names: Record<string, string> = { configContents: 'contents of its Configs', secretContents: 'contents of its Secrets', restartedAt: 'restarted' };
	const fields = c.fields.map((f) => {
		const name = names[f.name.replace(/^job\./, '')] ?? f.name;
		return f.from || f.to ? `${name} ${f.from || 'none'} to ${f.to || 'none'}` : name + (f.maybe ? again : '');
	});
	return `${member}: ${fields.join(', ')}`;
}

/** The filters in the address of the History page. The dates are days, as 2026-12-28. */
export const filters = ['since', 'until', 'who', 'result', 'autoscaler'] as const;

/** Midnight in the user's time zone that begins a day, or another one days later; '' for what is not a day. */
function midnight(day: string, later = 0): string {
	const m = /^(\d{4})-(\d\d)-(\d\d)$/.exec(day);
	return m ? new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]) + later).toISOString() : '';
}

/** What to ask the server for, from the address of the page. */
export function historyQuery(page: Pick<URLSearchParams, 'get'>): URLSearchParams {
	const get = (name: string) => page.get(name) ?? '';
	const all = {
		before: get('before'),
		from: midnight(get('since')),
		to: midnight(get('until'), 1), // that day too
		who: get('who'),
		result: get('result'),
		autoscaler: get('autoscaler')
	};
	return new URLSearchParams(Object.entries(all).filter(([, v]) => v !== ''));
}

/** The path of the History page with the same filters, from another revision or the newest. */
export function historyPath(box: string, page: Pick<URLSearchParams, 'get'>, before?: number): string {
	const q = new URLSearchParams(filters.flatMap((f) => (page.get(f) ? [[f, page.get(f) ?? '']] : [])));
	if (before) q.set('before', String(before));
	return `/boxes/${box}/history${q.size ? `?${q}` : ''}`;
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
