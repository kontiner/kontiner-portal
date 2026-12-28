<script lang="ts">
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import Table from '#lib/Table.svelte';
	import UsageCell from '#lib/UsageCell.svelte';
	import UsageHistory from '#lib/UsageHistory.svelte';
	import { getWorkload } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { instanceStatus, workloadStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo } from '#lib/time.ts';
	import { formatBytes, formatUsedCores } from '#lib/units.ts';

	const box = $derived(page.params.name ?? '');
	const name = $derived(page.params.workload ?? '');
	// Another workload starts afresh, so one never shows another's data.
	const workload = $derived.by(() => {
		const [inBox, of] = [box, name];
		return new Polled((signal) => getWorkload(inBox, of, signal));
	});
	$effect(() => workload.start());

	const w = $derived(workload.data);
</script>

{#snippet unknown()}<span class="text-stone-500 dark:text-stone-400">Unknown</span>{/snippet}

<svelte:head><title>{name} · {box} · Kontiner Portal</title></svelte:head>

<nav aria-label="Breadcrumb" class="text-sm text-stone-500 dark:text-stone-400">
	<a href="/" class="hover:underline">Boxes</a> /
	<a href="/boxes/{box}" class="hover:underline">{box}</a>
</nav>
<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold break-all">{name}</h1>
	<Button.Root onclick={() => workload.load()} class={[button, 'ml-auto']}>Refresh</Button.Root>
</div>

<Problem problem={workload.problem} loadedAt={w && workload.loadedAt} />

{#if w}
	<dl class="mb-6 flex flex-wrap gap-x-10 gap-y-3 text-sm [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400">
		<div><dt>Status</dt><dd><StatusDot status={workloadStatus(w)} /></dd></div>
		<div><dt>Ready</dt><dd>{w.ready}/{w.replicas}</dd></div>
		<div><dt>CPU cores</dt><dd><UsageCell usage={w.cpu} kind="cpu" /></dd></div>
		<div><dt>RAM</dt><dd><UsageCell usage={w.memory} kind="memory" /></dd></div>
		<div><dt>Image</dt><dd class="break-all">{w.image}</dd></div>
	</dl>

	<UsageHistory of={{ box, workload: name }} />

	<Table
		title="Instances"
		empty="This workload has no instances."
		columns={['ID', 'Status', 'Node', 'Revision', 'CPU cores', 'RAM', 'Last report']}
		numeric={['Revision', 'CPU cores', 'RAM']}
		items={w.items}
	>
		{#snippet row(i)}
			<th scope="row" class="break-all">
				<a href="/boxes/{box}/instances/{i.id}" class="hover:underline">{i.id}</a>
			</th>
			<td class="whitespace-nowrap"><StatusDot status={instanceStatus(i)} /></td>
			<td>{i.node}</td>
			<td class="text-right tabular-nums">
				{i.revision}{#if i.revision !== w.revision}<span class="text-stone-500 dark:text-stone-400">, old</span>{/if}
			</td>
			<td class="text-right tabular-nums">
				{#if i.cpuCores === undefined}{@render unknown()}{:else}{formatUsedCores(i.cpuCores)}{/if}
			</td>
			<td class="text-right whitespace-nowrap tabular-nums">
				{#if i.memoryBytes === undefined}{@render unknown()}{:else}{formatBytes(i.memoryBytes)}{/if}
			</td>
			<td class="break-words">
				{#if i.reportedAt}{formatAgo(i.reportedAt, workload.now)}{:else}{@render unknown()}{/if}
				{#if i.reason}<small>{i.reason}</small>{/if}
			</td>
		{/snippet}
	</Table>
{:else if !workload.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
