/** Which part of a list an answer holds. */
export interface Page {
	total: number;
	/** From 1. */
	page: number;
	pageSize: number;
}

/** Such as "51–100 of 10,000". */
export function rangeOf({ total, page, pageSize }: Page): string {
	const n = (x: number) => x.toLocaleString('en-US');
	return `${n((page - 1) * pageSize + 1)}–${n(Math.min(page * pageSize, total))} of ${n(total)}`;
}
