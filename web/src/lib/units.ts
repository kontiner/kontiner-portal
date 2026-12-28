/** At most one decimal, without a trailing .0. */
const short = (n: number) => String(Math.round(n * 10) / 10);

export function formatBytes(bytes: number): string {
	const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
	let i = 0;
	while (bytes >= 1024 && i < units.length - 1) {
		bytes /= 1024;
		i++;
	}
	return `${short(bytes)} ${units[i]}`;
}

/** Thousandths of a core as cores. */
export const formatCores = (millis: number) => String(millis / 1000);
