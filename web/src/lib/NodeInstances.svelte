<script lang="ts">
	import Pager from '#lib/Pager.svelte';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import Table from '#lib/Table.svelte';
	import { listNodeInstances, type NodeInstance } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { instanceStatus } from '#lib/status.ts';

	let { node }: { node: string } = $props();
	let page = $state(1);
	const list = new Polled((signal) => listNodeInstances(node, page, signal));
	$effect(() => {
		void page;
		return list.start();
	});
	export const refresh = () => list.load();
</script>

{#snippet row(i: NodeInstance)}
	<th scope="row"><a href="/boxes/{i.box}/instances/{i.id}" class="break-all hover:underline">{i.id}</a></th>
	<td><a href="/boxes/{i.box}" class="hover:underline">{i.box}</a></td>
	<td>
		{#if i.cronJob}{i.cronJob}<small>CronJob run</small>
		{:else}<a href="/boxes/{i.box}/workloads/{i.workload}" class="hover:underline">{i.workload}</a>{/if}
	</td>
	<td class="whitespace-nowrap"><StatusDot status={instanceStatus(i)} /></td>
{/snippet}

{#if list.data}
	<Table
		title="Running instances ({list.data.total.toLocaleString('en-US')})"
		empty="Nothing runs on this node."
		columns={['Instance', 'Box', 'Workload or CronJob', 'Status']}
		items={list.data.items}
		{row}
	/>
	<Pager of={list.data} what="instances" onpage={(to) => (page = to)} />
{:else}
	<h2 class="mt-6 mb-2 font-semibold">Running instances</h2>
	{#if !list.problem}<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>{/if}
{/if}
<Problem problem={list.problem} loadedAt={list.data && list.loadedAt} />
