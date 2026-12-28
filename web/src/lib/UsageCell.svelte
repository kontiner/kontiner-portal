<script lang="ts">
	import type { Usage } from './api.ts';
	import { formatBytes, formatCores, formatUsedCores } from './units.ts';

	/** What a workload or a Box uses, and what all its replicas requested and may use. */
	let { usage, kind }: { usage: Usage; kind: 'cpu' | 'memory' } = $props();
	const used = $derived(kind === 'cpu' ? formatUsedCores : formatBytes);
	// Exact: a request can be less than 0.01 of a core.
	const bound = $derived(kind === 'cpu' ? (n: number) => formatCores(Math.round(n * 1000)) : formatBytes);
</script>

<span class="whitespace-nowrap">
	{usage.used === undefined ? 'Unknown' : used(usage.used)}{#if usage.partial}<span
			title="Some instances have not reported lately.">, partial</span
		>{/if}
</span>
{#if usage.requested !== undefined}
	<span class="block text-xs whitespace-nowrap text-stone-500 dark:text-stone-400">{bound(usage.requested)} requested</span>
	<span class="block text-xs whitespace-nowrap text-stone-500 dark:text-stone-400">
		{usage.limit === undefined ? 'no limit' : `limit ${bound(usage.limit)}`}
	</span>
{/if}
