import type { Node } from './api.ts';
import { formatBytes } from './units.ts';

/** What the master accepts as the name of a volume. */
export const namePattern = '[a-z0-9]([a-z0-9\\-]{0,61}[a-z0-9])?';

export const sizeUnits = { MiB: 2 ** 20, GiB: 2 ** 30, TiB: 2 ** 40 };

/** Why a new volume cannot go on this node, or ''. The server checks it again. */
export function unfit(n: Node, bytes = 0): string {
	if (!n.ready) return 'not ready';
	if (n.draining) return 'draining';
	if (n.cordoned) return 'cordoned';
	if (n.diskPressure) return 'disk almost full';
	if (n.disk.free === undefined) return 'free disk unknown';
	if (bytes > n.disk.free) return `only ${formatBytes(n.disk.free)} free`;
	return '';
}
