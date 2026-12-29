import type { Box } from './api.ts';
import { boxStatus } from './status.ts';

export type BoxColumn = 'name' | 'status' | 'ready' | 'cpu' | 'memory' | 'revision' | 'updated';

export interface Order {
	column: BoxColumn;
	down: boolean;
}

/** What a column sorts by, not the text that it shows; undefined when it is not known. */
const values: Record<BoxColumn, (b: Box) => string | number | undefined> = {
	name: (b) => b.name,
	status: (b) => boxStatus(b).label,
	ready: (b) => b.ready,
	cpu: (b) => b.cpu.used,
	memory: (b) => b.memory.used,
	revision: (b) => b.revision,
	updated: (b) => {
		const at = Date.parse(b.updatedAt);
		return at > 0 ? at : undefined; // Go's zero time is before 1970
	}
};

/**
 * Returns the Boxes in order, in a new list. Those without a value come last
 * either way, and equal ones are in the order of their names.
 */
export function sortBoxes(boxes: Box[], { column, down }: Order): Box[] {
	const compare = (x: string | number, y: string | number) => (x < y ? -1 : x > y ? 1 : 0);
	return boxes
		.map((box) => ({ box, value: values[column](box) }))
		.sort((a, b) => {
			const names = compare(a.box.name, b.box.name);
			if (a.value === undefined || b.value === undefined) {
				return Number(a.value === undefined) - Number(b.value === undefined) || names;
			}
			return compare(a.value, b.value) * (down ? -1 : 1) || names;
		})
		.map((x) => x.box);
}

/** The order after a click on a column's title: up, and down when it was up. */
export function nextOrder(now: Order, column: BoxColumn): Order {
	return { column, down: now.column === column && !now.down };
}
