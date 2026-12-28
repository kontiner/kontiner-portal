<script lang="ts">
	import { Button } from 'bits-ui';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import Table from '#lib/Table.svelte';
	import { ApiError, listNodes } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { load, seesNodes, session } from '#lib/session.svelte.ts';
	import { nodeStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo } from '#lib/time.ts';
	import { formatBytes, formatCores } from '#lib/units.ts';

	const allowed = $derived(!!session.user && seesNodes(session.user));

	const nodes = new Polled(async (signal) => {
		try {
			return await listNodes(signal);
		} catch (err) {
			// The user was limited meanwhile: the menu must change too.
			if (err instanceof ApiError && err.code === 'forbidden') await load();
			throw err;
		}
	});
	$effect(() => {
		if (allowed) return nodes.start();
	});
</script>

<svelte:head><title>Nodes · Kontiner Portal</title></svelte:head>

{#if !allowed}
	<p class="text-sm">Only users who may see every Box can see the nodes.</p>
{:else}
	<div class="flex justify-end">
		<Button.Root onclick={() => nodes.load()} class={button}>Refresh</Button.Root>
	</div>
	<Problem problem={nodes.problem} loadedAt={nodes.data && nodes.loadedAt} />
	{#if nodes.data}
		<Table
			title="Nodes"
			empty="This cluster has no nodes."
			columns={['Name', 'Status', 'Last report', 'CPU for instances', 'Memory for instances', 'Free disk', 'Version']}
			numeric={['CPU for instances', 'Memory for instances', 'Free disk']}
			items={nodes.data}
		>
			{#snippet row(n)}
				<th scope="row">{n.name}<small>{n.arch}</small></th>
				<td><StatusDot status={nodeStatus(n)} /></td>
				<td class="whitespace-nowrap">{n.lastHeartbeat ? formatAgo(n.lastHeartbeat, nodes.now) : 'never'}</td>
				<td class="text-right tabular-nums">{formatCores(n.allocatable.cpuMillis)} cores</td>
				<td class="text-right tabular-nums">{formatBytes(n.allocatable.memBytes)}</td>
				<td class="text-right tabular-nums">{n.lastHeartbeat ? formatBytes(n.freeDiskBytes) : 'Unknown'}</td>
				<td>{n.agentVersion}</td>
			{/snippet}
		</Table>
	{:else if !nodes.problem}
		<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
	{/if}
{/if}
