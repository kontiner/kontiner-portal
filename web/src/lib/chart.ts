/** What a chart shows: cores of CPU, or bytes of memory or disk. */
export type Kind = 'cpu' | 'memory' | 'disk';

/** Round values from 0 to at least max, two to five steps apart. */
export function ticks(max: number, kind: Kind): number[] {
	// A chart of almost nothing must not look like much.
	max = Math.max(max, kind === 'cpu' ? 0.04 : 4 * 2 ** 20);
	const steps = kind === 'cpu' ? [1, 2, 5] : [1, 2, 4, 8, 16, 32, 64, 128, 256, 512];
	const base = kind === 'cpu' ? 10 : 1024;
	let unit = kind === 'cpu' ? 0.01 : 1;
	for (; ; unit *= base) {
		for (const s of steps) {
			const n = Math.ceil(max / (s * unit) - 1e-9);
			if (n <= 4) return Array.from({ length: n + 1 }, (_, i) => Number((i * s * unit).toPrecision(12)));
		}
	}
}

/** The SVG path of a line, broken where a value is not known. */
export function linePath(values: (number | null)[], x: (i: number) => number, y: (v: number) => number): string {
	let d = '';
	values.forEach((v, i) => {
		if (v === null) return;
		const first = i === 0 || values[i - 1] === null;
		const point = `${x(i).toFixed(1)} ${y(v).toFixed(1)}`;
		d += first ? `M${point}` : `L${point}`;
		// A value alone is a dot: the line's ends are round.
		if (first && (values[i + 1] ?? null) === null) d += `L${point}`;
	});
	return d;
}
