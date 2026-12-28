import { expect, test } from 'vitest';
import { goneFrom, keepExisting, nothing, problemOf, request, toYAML, type Edits } from './environment.ts';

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
