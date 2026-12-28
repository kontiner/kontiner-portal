import { expect, it } from 'vitest';
import { formatBytes, formatCores, formatUsedCores } from './units.ts';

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
