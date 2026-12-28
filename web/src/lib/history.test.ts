import { expect, it } from 'vitest';
import { comparePath, describe, historyPath, historyQuery, how, result, who } from './history.ts';

it.each([
	['kontiner:operators/alice', 'alice'],
	['kontiner:deployers/ci/main', 'ci/main'],
	['system:autoscaler', 'Autoscaler'],
	['system:plugins', 'Kontiner'],
	['kontiner:controller/refresh', 'Kontiner'],
	['alice', 'alice'],
	['', 'Unknown']
])('%s is %s', (caller, want) => expect(who(caller)).toBe(want));

it.each([
	['apply', undefined, 'Apply'],
	['rollback', 3, 'Rollback to 3'],
	['', undefined, 'Unknown']
])('%s, %s: %s', (action, rolledBackTo, want) => expect(how({ action, rolledBackTo })).toBe(want));

it('asks for whole days', () => {
	const q = historyQuery(new URLSearchParams('since=2026-12-27&until=2026-12-31&who=ci&result=&before=9&other=1'));
	expect([...q.keys()]).toEqual(['before', 'from', 'to', 'who']);
	expect(new Date(q.get('from') ?? '')).toEqual(new Date(2026, 11, 27));
	expect(new Date(q.get('to') ?? '')).toEqual(new Date(2027, 0, 1));
	expect(historyQuery(new URLSearchParams('since=x&until=')).size).toBe(0);
});

it('keeps the filters on other pages', () => {
	const page = new URLSearchParams('who=a%26b&result=failed&before=9&other=1');
	expect(historyPath('shop', page, 5)).toBe('/boxes/shop/history?who=a%26b&result=failed&before=5');
	expect(historyPath('shop', page)).toBe('/boxes/shop/history?who=a%26b&result=failed');
	expect(historyPath('shop', new URLSearchParams())).toBe('/boxes/shop/history');
});

it('compares from the older one', () => {
	expect(comparePath('shop', 7, 3)).toBe('/boxes/shop/history/compare?from=3&to=7');
	expect(comparePath('shop', 3, 7)).toBe('/boxes/shop/history/compare?from=3&to=7');
});

it('describes changes', () => {
	const web = { kind: 'Workload', name: 'web' };
	expect(describe({ ...web, change: 'added', fields: [] })).toBe('Workload web added');
	expect(describe({ kind: 'Cert', name: 'c', change: 'changed', fields: [] })).toBe('Cert c changed');
	expect(describe({ ...web, change: 'changed', fields: [{ name: 'restartedAt' }] })).toBe('Workload web: restarted');
	const fields = [{ name: 'image', from: 'a:1', to: 'a:2' }, { name: 'env' }, { name: 'job.secretContents' }, { name: 'replicas', to: '2' }];
	expect(describe({ ...web, change: 'changed', fields })).toBe(
		'Workload web: image a:1 to a:2, env, contents of its Secrets, replicas none to 2'
	);
	expect(describe({ ...web, change: 'changed', maybe: true, fields: [] })).toBe('Workload web changed (maybe the same again)');
	expect(describe({ ...web, change: 'changed', fields: [{ name: 'env', maybe: true }, { name: 'args', maybe: false }] })).toBe(
		'Workload web: env (maybe the same again), args'
	);
});

it.each([
	['Succeeded', 'Succeeded', 'good'],
	['Failed', 'Failed', 'bad'],
	['Aborted', 'Aborted', 'busy'],
	['Aborting', 'In progress', 'busy'],
	['Pending', 'In progress', 'busy'],
	['', 'Unknown', 'busy']
])('phase %s: %s', (phase, label, tone) => expect(result(phase)).toEqual({ label, tone }));
