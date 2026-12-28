<script lang="ts">
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import { getWorkload } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { instanceStatus, workloadStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';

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
		<div><dt>Image</dt><dd class="break-all">{w.image}</dd></div>
	</dl>

	<h2 class="mb-2 font-semibold">Instances</h2>
	{#if w.items.length === 0}
		<p class="text-sm text-stone-500 dark:text-stone-400">This workload has no instances.</p>
	{:else}
		<div class="overflow-x-auto rounded-lg border border-stone-200 bg-white dark:border-stone-800 dark:bg-stone-900">
			<table class="w-full text-left text-sm">
				<thead class="border-b border-stone-200 text-stone-500 dark:border-stone-800 dark:text-stone-400">
					<tr>
						<th scope="col" class="px-4 py-2 font-medium">ID</th>
						<th scope="col" class="px-4 py-2 font-medium">Status</th>
						<th scope="col" class="px-4 py-2 font-medium">Node</th>
						<th scope="col" class="px-4 py-2 text-right font-medium">Revision</th>
						<th scope="col" class="px-4 py-2 font-medium">Last report</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-stone-100 dark:divide-stone-800">
					{#each w.items as i (i.id)}
						<tr>
							<th scope="row" class="px-4 py-2 font-medium break-all">{i.id}</th>
							<td class="px-4 py-2 whitespace-nowrap"><StatusDot status={instanceStatus(i)} /></td>
							<td class="px-4 py-2">{i.node}</td>
							<td class="px-4 py-2 text-right tabular-nums">
								{i.revision}{#if i.revision !== w.revision}<span class="text-stone-500 dark:text-stone-400">, old</span>{/if}
							</td>
							<td class="px-4 py-2 break-words">{i.reason}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
{:else if !workload.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
