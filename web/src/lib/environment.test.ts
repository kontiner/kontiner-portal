import { expect, test } from 'vitest';
import { goneFrom, keepExisting, keys, nothing, problemOf, rebase, request, toYAML, type Edits } from './environment.ts';

const edits: Edits = { changed: { A: '' }, removed: ['B'], added: [{ name: 'C', value: 'x "y"\nz: #1' }] };

test('names', () => {
	const add = (...names: string[]) => problemOf({ changed: {}, removed: [], added: names.map((name) => ({ name, value: '' })) }, ['A']);
	expect(add('_a1', 'B')).toBe('');
	for (const bad of ['', '1a', 'a-b', 'a b', 'é', 'a'.repeat(257)]) expect(add(bad)).not.toBe('');
	expect(add('A')).toBe('A is there already.');
	expect(add('B', 'B')).toBe('B is there already.');
});

test('an empty value is a change', () => {
	expect(nothing(edits)).toBe(false);
	expect(nothing({ changed: { A: '' }, removed: [], added: [] })).toBe(false);
	expect(nothing({ changed: {}, removed: [], added: [] })).toBe(true);
	expect(request(edits)).toEqual({ set: { A: '', C: 'x "y"\nz: #1' }, remove: ['B'] });
});

test('keeps edits of variables that still exist', () => {
	expect(keepExisting(edits, ['B'])).toEqual({ changed: {}, removed: ['B'], added: edits.added });
	expect([goneFrom(edits, ['B']), goneFrom(edits, []), goneFrom(edits, ['A', 'B'])]).toEqual([['A'], ['A', 'B'], []]);
	expect(keepExisting(edits, [])).toEqual({ changed: {}, removed: [], added: edits.added });
});

test('YAML', () => {
	expect(toYAML(edits)).toBe('spec:\n  env:\n    - { name: A, value: "" }\n    - { name: C, value: "x \\"y\\"\\nz: #1" }');
});

test('keys of a Config', () => {
	const add = (name: string) => problemOf({ changed: {}, removed: [], added: [{ name, value: '' }] }, ['app.conf'], keys);
	expect(['a', '_a-1.B', '0', 'x'.repeat(128)].map(add)).toEqual(['', '', '', '']);
	expect(add('')).toMatch(/^Each new key needs a name: /);
	for (const name of ['.a', '-a', 'a/b', '../x', 'a b', 'é', 'x'.repeat(129)]) expect(add(name)).toContain('is not a valid name: only letters');
	expect(add('app.conf')).toBe('app.conf is there already.');
});

test('rebase keeps every value that the user typed', () => {
	const edits: Edits = { changed: { A: '1', B: '2' }, removed: ['C', 'D'], added: [{ name: 'E', value: '3' }, { name: 'F', value: '4' }] };
	expect(rebase(edits, ['A', 'B', 'C', 'D'])).toEqual(edits);
	expect(rebase(edits, ['A', 'C', 'E'])).toEqual({ changed: { A: '1', E: '3' }, removed: ['C'], added: [{ name: 'F', value: '4' }, { name: 'B', value: '2' }] });
	expect(rebase(edits, [])).toEqual({ changed: {}, removed: [], added: [...edits.added, { name: 'A', value: '1' }, { name: 'B', value: '2' }] });
});
