import { expect, it } from 'vitest';
import { formatBytes, formatCores, formatUsedCores, formatVolume } from './units.ts';

it.each([
	[0, '0 B'],
	[1023, '1023 B'],
	[64 * 2 ** 20, '64 MiB'],
	[1.5 * 2 ** 30, '1.5 GiB'],
	[5000 * 2 ** 40, '5000 TiB']
])('%d bytes is %s', (bytes, want) => expect(formatBytes(bytes)).toBe(want));

it.each([
	[0, '0'],
	[250, '0.25'],
	[2000, '2']
])('%d millicores is %s', (millis, want) => expect(formatCores(millis)).toBe(want));

it.each([
	[0, '0'],
	[0.0004, '<0.01'],
	[0.254, '0.25'],
	[2, '2']
])('uses %d cores: %s', (cores, want) => expect(formatUsedCores(cores)).toBe(want));

it.each([
	[{ usedBytes: 0, unlimited: true }, '0 B', 'no limit'],
	[{ usedBytes: 2 ** 30, limitBytes: 20 * 2 ** 30, unlimited: false }, '1 GiB', 'limit 20 GiB'],
	[{ limitBytes: 0, unlimited: false }, 'Unknown', 'limit 0 B'],
	[{ usedBytes: 5, unlimited: false }, '5 B', 'limit unknown'],
	[{ unlimited: false }, 'Unknown', 'limit unknown']
])('volume %j: %s, %s', (v, used, limit) => expect(formatVolume(v)).toEqual({ used, limit }));
