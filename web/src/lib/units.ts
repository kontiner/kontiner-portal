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

/** What an instance uses, with two decimals as 0.01 of a core matters. */
export function formatUsedCores(cores: number): string {
	if (cores > 0 && cores < 0.01) return '<0.01';
	return String(Math.round(cores * 100) / 100);
}

/** Thousandths of a core as cores. */
export const formatCores = (millis: number) => String(millis / 1000);

/** What a volume uses, and its own limit: not the free space of its node. */
export function formatVolume(v: { usedBytes?: number; limitBytes?: number; unlimited: boolean }): { used: string; limit: string } {
	return {
		used: v.usedBytes === undefined ? 'Unknown' : formatBytes(v.usedBytes),
		limit: v.limitBytes !== undefined ? `limit ${formatBytes(v.limitBytes)}` : v.unlimited ? 'no limit' : 'limit unknown'
	};
}
