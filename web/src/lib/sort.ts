/** The columns that the server sorts Boxes by. */
export type BoxColumn = 'name' | 'status' | 'ready' | 'cpu' | 'memory' | 'revision' | 'updated';

export interface Order {
	column: BoxColumn;
	down: boolean;
}

/** The order after a click on a column's title: up, and down when it was up. */
export function nextOrder(now: Order, column: BoxColumn): Order {
	return { column, down: now.column === column && !now.down };
}
