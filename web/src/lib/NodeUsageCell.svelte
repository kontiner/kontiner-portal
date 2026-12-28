<script lang="ts">
	import type { NodeUsage } from './api.ts';
	import { formatBytes, formatCores, formatUsedCores } from './units.ts';

	/** What a node's host uses, the part of instances, and what they may reserve. */
	let { usage, kind }: { usage: NodeUsage; kind: 'cpu' | 'memory' } = $props();
	const used = $derived(kind === 'cpu' ? formatUsedCores : formatBytes);
	const bound = $derived(kind === 'cpu' ? (n: number) => formatCores(Math.round(n * 1000)) : formatBytes);
</script>

<span class="whitespace-nowrap">
	{usage.used === undefined ? 'Unknown' : used(usage.used)}{#if usage.capacity !== undefined}&nbsp;of {bound(usage.capacity)}{/if}
</span>
<small class="whitespace-nowrap">
	instances: {usage.instances === undefined ? 'unknown' : used(usage.instances)}{#if usage.partial}<span
			title="Some instances have not reported lately.">, partial</span
		>{/if}
</small>
<small class="whitespace-nowrap">{bound(usage.allocatable)} reservable</small>
