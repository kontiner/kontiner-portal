import { expect, test } from 'vitest';
import { formatScaling, scalingNote } from './scaling.ts';

const autoscaler = { min: 2, max: 6, target: 0.7 };

test('how it scales', () => {
	expect(formatScaling({ scaling: 'horizontal', autoscaler })).toBe('2 to 6 replicas, to use 70% of the CPU request');
	expect(formatScaling({ scaling: 'horizontal', autoscaler: { ...autoscaler, now: 0.451 } })).toBe('2 to 6 replicas, to use 70% of the CPU request (now 45%)');
	expect(formatScaling({ scaling: 'horizontal' })).toBe('By its CPU use');
	expect(formatScaling({ scaling: 'manual' })).toBe('Fixed number of replicas');
	expect(formatScaling({ scaling: '' })).toBe('');
});

test('before a change of the replicas', () => {
	expect(scalingNote({ scaling: 'horizontal', autoscaler }, 3)).toContain('from 2 to 6');
	expect(scalingNote({ scaling: 'horizontal', autoscaler }, 0)).toContain('leaves it stopped');
	expect(scalingNote({ scaling: 'horizontal' }, 3)).toContain('can change the number again');
	expect(scalingNote({ scaling: '' }, 3)).toMatch(/^If /);
	expect(scalingNote({ scaling: 'manual' }, 3)).toBe('');
});
