<script lang="ts">
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import { getBox } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { boxStatus, lastRunStatus, workloadStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';

	const name = $derived(page.params.name ?? '');
	// Another name starts afresh, so one Box never shows another's data.
	const box = $derived.by(() => {
		const of = name;
		return new Polled((signal) => getBox(of, signal));
	});
	$effect(() => box.start());

	const b = $derived(box.data);
</script>

<svelte:head><title>{name} · Kontiner Portal</title></svelte:head>

<a href="/" class="text-sm text-stone-500 hover:underline dark:text-stone-400">Boxes</a>
<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold break-all">{name}</h1>
	<Button.Root onclick={() => box.load()} class={[button, 'ml-auto']}>Refresh</Button.Root>
</div>

<Problem problem={box.problem} loadedAt={b && box.loadedAt} />

{#if b}
	<dl class="mb-6 flex flex-wrap gap-x-10 gap-y-3 text-sm [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400">
		<div><dt>Status</dt><dd><StatusDot status={boxStatus(b)} /></dd></div>
		<div><dt>Ready</dt><dd>{b.ready}/{b.instances}</dd></div>
		<div>
			<dt>Revision</dt>
			<dd>
				{b.revision}{#if b.lastSucceededRevision !== b.revision}, last good: {b.lastSucceededRevision || 'none'}{/if}
			</dd>
		</div>
		<div><dt>Updated</dt><dd>{formatDateTime(b.updatedAt)}, {formatAgo(b.updatedAt, box.now)}</dd></div>
	</dl>

	<h2 class="mb-2 font-semibold">Workloads</h2>
	{#if b.workloads.length === 0}
		<p class="text-sm text-stone-500 dark:text-stone-400">This Box has no workloads.</p>
	{:else}
		<div class="overflow-x-auto rounded-lg border border-stone-200 bg-white dark:border-stone-800 dark:bg-stone-900">
			<table class="w-full text-left text-sm">
				<thead class="border-b border-stone-200 text-stone-500 dark:border-stone-800 dark:text-stone-400">
					<tr>
						<th scope="col" class="px-4 py-2 font-medium">Name</th>
						<th scope="col" class="px-4 py-2 font-medium">Status</th>
						<th scope="col" class="px-4 py-2 text-right font-medium">Ready</th>
						<th scope="col" class="px-4 py-2 font-medium">Image</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-stone-100 dark:divide-stone-800">
					{#each b.workloads as w (w.name)}
						<tr>
							<th scope="row" class="px-4 py-2 font-medium">
								<a href="/boxes/{name}/workloads/{w.name}" class="hover:underline">{w.name}</a>
							</th>
							<td class="px-4 py-2 whitespace-nowrap"><StatusDot status={workloadStatus(w)} /></td>
							<td class="px-4 py-2 text-right tabular-nums">{w.ready}/{w.replicas}</td>
							<td class="px-4 py-2 break-all">{w.image}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}

	<h2 class="mt-6 mb-2 font-semibold">CronJobs</h2>
	{#if b.cronJobs.length === 0}
		<p class="text-sm text-stone-500 dark:text-stone-400">This Box has no CronJobs.</p>
	{:else}
		<div class="overflow-x-auto rounded-lg border border-stone-200 bg-white dark:border-stone-800 dark:bg-stone-900">
			<table class="w-full text-left text-sm">
				<thead class="border-b border-stone-200 text-stone-500 dark:border-stone-800 dark:text-stone-400">
					<tr>
						<th scope="col" class="px-4 py-2 font-medium">Name</th>
						<th scope="col" class="px-4 py-2 font-medium">Schedule</th>
						<th scope="col" class="px-4 py-2 font-medium">Last run</th>
						<th scope="col" class="px-4 py-2 font-medium">Next run</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-stone-100 dark:divide-stone-800 [&_small]:block [&_small]:text-xs [&_small]:text-stone-500 dark:[&_small]:text-stone-400">
					{#each b.cronJobs as j (j.name)}
						<tr class="align-top">
							<th scope="row" class="px-4 py-2 font-medium">{j.name}</th>
							<td class="px-4 py-2 whitespace-nowrap"><code>{j.schedule}</code><small>{j.timeZone}</small></td>
							<td class="px-4 py-2">
								{#if j.last}
									<StatusDot status={lastRunStatus(j.last)} />
									<small>{formatDateTime(j.last.scheduled)}, {formatAgo(j.last.scheduled, box.now)}</small>
									{#if j.last.reason}<small>{j.last.reason}</small>{/if}
								{:else}
									No runs yet
								{/if}
							</td>
							<td class="px-4 py-2">
								{#if j.suspend}Suspended{:else if j.next}{formatDateTime(j.next)}{:else}None planned{/if}
								{#if j.waiting}<small>Waiting: {j.waiting}</small>{/if}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
{:else if !box.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
