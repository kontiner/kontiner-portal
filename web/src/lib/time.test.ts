import { describe, expect, it } from 'vitest';
import { formatAgo, formatDateTime, formatOffset } from './time.ts';

describe('formatOffset', () => {
	it.each([
		[420, 'UTC+7'],
		[0, 'UTC+0'],
		[-210, 'UTC-3:30'],
		[345, 'UTC+5:45']
	])('%i minutes is %s', (minutes, want) => expect(formatOffset(minutes)).toBe(want));
});

describe('formatDateTime', () => {
	it('uses the format of the plan', () => {
		const local = new Date(2026, 11, 5, 4, 3, 7);
		expect(formatDateTime(local.toISOString())).toMatch(
			/^2026-12-05 04:03:07 \(UTC[+-]\d+(:\d\d)?\)$/
		);
	});
	it('does not show a wrong date', () => expect(formatDateTime('')).toBe('unknown'));
});

describe('formatAgo', () => {
	const now = Date.parse('2026-12-25T12:00:00Z');
	it.each([
		['2026-12-25T12:00:05Z', 'just now'],
		['2026-12-25T11:59:51Z', 'just now'],
		['2026-12-25T11:59:50Z', '10 s ago'],
		['2026-12-25T11:59:01Z', '59 s ago'],
		['2026-12-25T11:59:00Z', '1 min ago'],
		['2026-12-25T09:00:01Z', '2 h ago'],
		['2026-12-24T12:00:00Z', '1 day ago'],
		['2026-12-13T11:00:00Z', '12 days ago'],
		['', 'unknown']
	])('%s is %s', (at, want) => expect(formatAgo(at, now)).toBe(want));
});
