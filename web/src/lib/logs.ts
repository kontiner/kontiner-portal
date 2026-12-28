import type { LogLine, LogPage } from './api.ts';

/** The most lines that a page keeps. */
export const maxLines = 5000;

export interface Row extends LogLine {
	key: number;
	/** Lines before this one are missing. */
	gap: boolean;
}

/**
 * Follows a log: every call of the returned function asks get for the lines
 * after the last ones, and returns all lines so far.
 */
export function follow(get: (cursor: string, signal?: AbortSignal) => Promise<LogPage>) {
	let cursor = '';
	let rows: Row[] = [];
	let key = 0;
	return async (signal?: AbortSignal) => {
		const from = cursor;
		const page = await get(from, signal);
		// Another call was faster: it already has these lines.
		if (cursor !== from) return rows;
		cursor = page.cursor;
		const added = page.lines.map((l, i) => ({ ...l, key: key++, gap: page.gap && i === 0 }));
		if (added.length) rows = [...rows, ...added].slice(-maxLines);
		return rows;
	};
}
