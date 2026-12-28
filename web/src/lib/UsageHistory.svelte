<script lang="ts">
	import Problem from './Problem.svelte';
	import UsageChart from './UsageChart.svelte';
	import { getUsageHistory, type UsageSeries } from './api.ts';
	import { Polled } from './polled.svelte.ts';
	import { formatClock } from './time.ts';
	import { formatBytes, formatUsedCores } from './units.ts';

	let { box }: { box: string } = $props();
	const history = $derived.by(() => {
		const of = box;
		return new Polled((signal) => getUsageHistory(of, signal), 30_000);
	});
	$effect(() => history.start());

	const h = $derived(history.data);
	const at = $derived((i: number) => new Date(h?.start ?? 0).getTime() + i * (h?.step ?? 0) * 1000);
	const partial = $derived(!!h && h.cpu.partial.length + h.memory.partial.length > 0);
	const cell = (s: UsageSeries, i: number, format: (n: number) => string) => {
		const v = s.values[i];
		return v === null ? 'Unknown' : format(v) + (s.partial.includes(i) ? ', partial' : '');
	};
	let open = $state(false);
</script>

<h2 class="mt-6 mb-2 font-semibold">Last hour</h2>
<Problem problem={history.problem} loadedAt={h && history.loadedAt} />
{#if h && !h.on}
	<p class="text-sm text-stone-500 dark:text-stone-400">
		Usage history is off. It needs Prometheus: run <code>kt setup monitoring</code>, then start the portal with <code>--prometheus URL</code>.
	</p>
{:else if h}
	<div class="grid gap-4 lg:grid-cols-2">
		<UsageChart title="CPU cores of workloads" kind="cpu" series={h.cpu} {at} />
		<UsageChart title="RAM of workloads" kind="memory" series={h.memory} {at} />
	</div>
	{#if partial}
		<p class="mt-2 text-sm text-stone-500 dark:text-stone-400">
			At some times, not every instance had reported. The line is then lower than the real use; those values say “partial”.
		</p>
	{/if}
	<details bind:open class="mt-2 text-sm">
		<summary class="cursor-pointer text-stone-500 dark:text-stone-400">Show as a table</summary>
		{#if open}
			<div class="mt-2 max-h-64 max-w-md overflow-y-auto rounded-lg border border-stone-200 bg-white dark:border-stone-800 dark:bg-stone-900">
				<table class="w-full text-right tabular-nums [&_td]:px-4 [&_td]:py-1 [&_th]:px-4 [&_th]:py-1 [&_th]:font-medium">
					<thead class="sticky top-0 bg-white text-stone-500 dark:bg-stone-900 dark:text-stone-400">
						<tr><th scope="col" class="text-left">Time</th><th scope="col">CPU cores</th><th scope="col">RAM</th></tr>
					</thead>
					<tbody>
						{#each h.cpu.values.map((_, i) => h.cpu.values.length - 1 - i) as i (at(i))}
							<tr>
								<th scope="row" class="text-left">{formatClock(at(i), true)}</th>
								<td>{cell(h.cpu, i, formatUsedCores)}</td>
								<td>{cell(h.memory, i, formatBytes)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</details>
{:else if !history.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
