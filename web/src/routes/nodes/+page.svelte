<script lang="ts">
	import { Button } from 'bits-ui';
	import Dialog from '#lib/Dialog.svelte';
	import JoinForm from '#lib/JoinForm.svelte';
	import NodeUsageCell from '#lib/NodeUsageCell.svelte';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import Table from '#lib/Table.svelte';
	import VolumeForm from '#lib/VolumeForm.svelte';
	import { ApiError, listNodes } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { load, seesNodes, session } from '#lib/session.svelte.ts';
	import { nodeStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo } from '#lib/time.ts';
	import { formatBytes } from '#lib/units.ts';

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

	let creating = $state(false);
	let adding = $state(false);
</script>

<svelte:head><title>Nodes · Kontiner Portal</title></svelte:head>

{#if !allowed}
	<p class="text-sm">Only users who may see every Box can see the nodes.</p>
{:else}
	<div class="flex flex-wrap justify-end gap-3">
		{#if nodes.data && session.user?.role === 'admin'}
			<Button.Root onclick={() => (adding = true)} class={button}>Add node</Button.Root>
		{/if}
		{#if nodes.data?.length && session.user?.role === 'admin'}
			<Button.Root onclick={() => (creating = true)} class={button}>Create volume</Button.Root>
		{/if}
		<Button.Root onclick={() => nodes.load()} class={button}>Refresh</Button.Root>
	</div>
	<Dialog bind:open={creating} title="Create a volume">
		<VolumeForm {nodes} onclose={() => (creating = false)} />
	</Dialog>
	<Dialog bind:open={adding} title="Add a node">
		<JoinForm {nodes} onclose={() => (adding = false)} />
	</Dialog>
	<Problem problem={nodes.problem} loadedAt={nodes.data && nodes.loadedAt} />
	{#if nodes.data}
		<Table
			title="Nodes"
			empty="This cluster has no nodes."
			columns={['Name', 'Status', 'Last report', 'CPU cores', 'RAM', 'Disk', 'Version']}
			numeric={['CPU cores', 'RAM', 'Disk']}
			items={nodes.data}
		>
			{#snippet row(n)}
				<th scope="row"><a href="/nodes/{n.name}" class="hover:underline">{n.name}</a><small>{n.arch}</small></th>
				<td><StatusDot status={nodeStatus(n)} /></td>
				<td class="whitespace-nowrap">{n.lastHeartbeat ? formatAgo(n.lastHeartbeat, nodes.now) : 'never'}</td>
				<td class="text-right tabular-nums"><NodeUsageCell usage={n.cpu} kind="cpu" /></td>
				<td class="text-right tabular-nums"><NodeUsageCell usage={n.memory} kind="memory" /></td>
				<td class="text-right whitespace-nowrap tabular-nums">
					{n.disk.used === undefined ? 'Unknown' : `${formatBytes(n.disk.used)} used`}
					{#if n.disk.free !== undefined}<small>{formatBytes(n.disk.free)} free</small>{/if}
				</td>
				<td>{n.agentVersion}</td>
			{/snippet}
		</Table>
	{:else if !nodes.problem}
		<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
	{/if}
{/if}
