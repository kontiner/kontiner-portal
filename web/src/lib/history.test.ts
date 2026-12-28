import { expect, it } from 'vitest';
import { describe, how, result, who } from './history.ts';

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

it('describes changes', () => {
	const web = { kind: 'Workload', name: 'web' };
	expect(describe({ ...web, change: 'added', fields: [] })).toBe('Workload web added');
	expect(describe({ kind: 'Cert', name: 'c', change: 'changed', fields: [] })).toBe('Cert c changed');
	const fields = [{ name: 'image', from: 'a:1', to: 'a:2' }, { name: 'env' }, { name: 'job.secretContents' }, { name: 'replicas', to: '2' }];
	expect(describe({ ...web, change: 'changed', fields })).toBe(
		'Workload web: image a:1 to a:2, env, contents of its Secrets, replicas none to 2'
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
