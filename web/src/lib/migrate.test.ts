import { expect, test } from 'vitest';
import { canAbort, limitedVolumes, migrationStep, volumeProgress } from './migrate.ts';

const m = { stage: 'copy', phase: 'Running', done: false, instance: 'shop-db-1', from: 'a', to: 'b', attempt: 1 };

test('steps', () => {
	expect(migrationStep(m)).toBe('Copying the volumes to b. The instance is down.');
	expect(migrationStep({ ...m, attempt: 2 })).toContain('(attempt 2)');
	expect(migrationStep({ ...m, stage: 'restart' })).toContain('on a again');
	expect(migrationStep({ ...m, stage: 'later' })).toBe('In progress.');
});

test('abort only before the new instance is ready', () => {
	expect(canAbort(m)).toBe(true);
	expect(canAbort({ ...m, phase: 'Aborting' })).toBe(false);
	for (const stage of ['commit', 'confirm', 'retire', 'undo', 'restart', 'done']) expect(canAbort({ ...m, stage })).toBe(false);
	expect(canAbort({ ...m, done: true })).toBe(false);
});

test('a volume is complete only once it is verified', () => {
	const v = { name: 'data', sizeBytes: 2 ** 30, sentBytes: 2 ** 29, verified: false };
	expect(volumeProgress(v)).toEqual({ part: 0.5, text: '512 MiB of about 1 GiB' });
	expect(volumeProgress({ ...v, sentBytes: 2 ** 31 }).part).toBe(0.99);
	expect(volumeProgress({ ...v, sentBytes: 0 })).toEqual({ part: 0, text: 'about 1 GiB' });
	expect(volumeProgress({ ...v, sizeBytes: 0, sentBytes: 0 }).text).toBe('waiting');
	expect(volumeProgress({ ...v, verified: true }).part).toBe(1);
});

test('limits that stay behind', () => {
	expect(limitedVolumes({ volumes: [{ name: 'data', limitBytes: 2 ** 30 }, { name: 'logs', unlimited: true }, { name: 'tmp' }] })).toEqual(['data (1 GiB)']);
});
