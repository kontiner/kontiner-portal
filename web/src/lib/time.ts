const two = (n: number) => String(n).padStart(2, '0');

/** A UTC offset such as UTC+7 or UTC-3:30. minutes is east of UTC. */
export function formatOffset(minutes: number): string {
	const abs = Math.abs(minutes);
	const rest = abs % 60;
	return `UTC${minutes < 0 ? '-' : '+'}${Math.floor(abs / 60)}${rest ? ':' + two(rest) : ''}`;
}

/** The date and time in the viewer's time zone: 2026-12-25 14:03:27 (UTC+7). */
export function formatDateTime(value: string): string {
	const d = new Date(value);
	if (Number.isNaN(d.getTime())) return 'unknown';
	const date = `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
	const time = `${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())}`;
	return `${date} ${time} (${formatOffset(-d.getTimezoneOffset())})`;
}

/** The time of day in the viewer's time zone: 14:03, or 14:03:27. */
export function formatClock(ms: number, seconds = false): string {
	const d = new Date(ms);
	return `${two(d.getHours())}:${two(d.getMinutes())}${seconds ? ':' + two(d.getSeconds()) : ''}`;
}

/** Without the year and the seconds: 12-25 14:03. */
export function formatDayClock(ms: number): string {
	const d = new Date(ms);
	return `${two(d.getMonth() + 1)}-${two(d.getDate())} ${formatClock(ms)}`;
}

/** As the value of an input of type datetime-local: 2026-12-25T14:03. */
export const inputDateTime = (ms: number) => `${new Date(ms).getFullYear()}-${formatDayClock(ms).replace(' ', 'T')}`;

/** Seconds as 30 s, 10 min, or 2 h. */
export function formatSpan(seconds: number): string {
	if (seconds % 3600 === 0) return `${seconds / 3600} h`;
	return seconds % 60 === 0 ? `${seconds / 60} min` : `${seconds} s`;
}

/** How long before now: "just now", "40 s ago", "5 min ago", "3 h ago", "12 days ago". */
export function formatAgo(value: string, now: number): string {
	const seconds = (now - new Date(value).getTime()) / 1000;
	if (Number.isNaN(seconds)) return 'unknown';
	if (seconds < 10) return 'just now'; // also a clock slightly behind the server's
	if (seconds < 60) return `${Math.floor(seconds)} s ago`;
	if (seconds < 3600) return `${Math.floor(seconds / 60)} min ago`;
	if (seconds < 86400) return `${Math.floor(seconds / 3600)} h ago`;
	const days = Math.floor(seconds / 86400);
	return days === 1 ? '1 day ago' : `${days} days ago`;
}
