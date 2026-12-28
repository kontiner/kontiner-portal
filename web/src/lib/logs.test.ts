import { expect, it } from 'vitest';
import type { LogPage } from './api.ts';
import { follow, maxLines } from './logs.ts';

const page = (cursor: string, ...texts: string[]): LogPage => ({
	cursor,
	gap: false,
	lines: texts.map((text) => ({ stream: 'stdout', text }))
});

it('adds the lines after the last ones', async () => {
	const pages: Record<string, LogPage> = { '': page('1', 'a', 'a'), '1': page('2'), '2': { ...page('3', 'b', 'c'), gap: true } };
	const next = follow(async (cursor) => pages[cursor]!);
	expect(await next()).toHaveLength(2);
	expect(await next()).toHaveLength(2);
	const rows = await next();
	expect(rows.map((r) => r.text)).toEqual(['a', 'a', 'b', 'c']);
	expect(rows.map((r) => r.gap)).toEqual([false, false, true, false]);
	expect(new Set(rows.map((r) => r.key)).size).toBe(4);
});

it('adds the lines once when two calls overlap', async () => {
	const next = follow(async (cursor) => (cursor === '' ? page('1', 'a') : page(cursor)));
	await Promise.all([next(), next()]);
	expect(await next()).toHaveLength(1);
});

it('asks again from the same place after a failure', async () => {
	const asked: string[] = [];
	let fail = false;
	const next = follow(async (cursor) => {
		asked.push(cursor);
		if (fail) throw new Error('down');
		return page('1', 'a');
	});
	await next();
	fail = true;
	await expect(next()).rejects.toThrow('down');
	fail = false;
	await next();
	expect(asked).toEqual(['', '1', '1']);
});

it('keeps only the newest lines', async () => {
	let n = 0;
	const next = follow(async () => page(String(++n), ...Array.from({ length: 1000 }, (_, i) => `${n}-${i}`)));
	for (let i = 0; i < 6; i++) await next();
	const rows = await next();
	expect(rows).toHaveLength(maxLines);
	expect(rows.at(-1)?.text).toBe('7-999');
});
