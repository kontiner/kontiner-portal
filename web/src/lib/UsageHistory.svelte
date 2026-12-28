<script lang="ts">
	import Problem from './Problem.svelte';
	import UsageChart from './UsageChart.svelte';
	import { getUsageHistory, type UsageHistory, type UsageRange, type UsageSeries } from './api.ts';
	import { Polled } from './polled.svelte.ts';
	import { formatClock, formatDayClock, formatOffset, formatSpan, inputDateTime } from './time.ts';
	import { button, field } from './styles.ts';
	import { formatBytes, formatUsedCores } from './units.ts';

	/** Of one workload, or of all in the Box without one. */
	let { box, workload }: { box: string; workload?: string } = $props();
	const of = $derived(`${box}/${workload ?? ''}`);
	const suffix = $derived(workload === undefined ? ' of workloads' : '');

	const presets = [
		{ range: '1h', name: '1 hour', every: 30_000 },
		{ range: '6h', name: '6 hours', every: 60_000 },
		{ range: '24h', name: '24 hours', every: 300_000 },
		{ range: '7d', name: '7 days', every: 300_000 }
	] as const;
	let range = $state.raw<UsageRange>({ range: '1h' });
	const preset = $derived(presets.find((p) => 'range' in range && p.range === range.range));

	let custom = $state(false);
	let from = $state('');
	let to = $state('');
	/** The answer before the last change, shown until the next one comes. */
	let before = $state.raw<{ of: string; data?: UsageHistory }>();

	const history = $derived.by(() => {
		const [ofBox, ofWorkload, ofRange] = [box, workload, range];
		return new Polled((signal) => getUsageHistory(ofBox, ofWorkload, ofRange, signal), preset?.every ?? 300_000);
	});
	$effect(() => history.start());

	function show(next: UsageRange) {
		before = { of, data: shown };
		range = next;
	}
	function openCustom() {
		custom = true;
		const now = Date.now();
		from ||= inputDateTime(now - 24 * 3600_000);
		to ||= inputDateTime(now);
	}
	function showCustom(e: SubmitEvent) {
		e.preventDefault();
		show({ from: new Date(from).toISOString(), to: new Date(to).toISOString() });
	}

	const waiting = $derived(!history.data && !history.problem);
	const shown = $derived(history.data ?? (waiting && before?.of === of ? before.data : undefined));
	const h = $derived(shown);
	const at = $derived((i: number) => new Date(h?.start ?? 0).getTime() + i * (h?.step ?? 0) * 1000);
	const partial = $derived(!!h && h.cpu.partial.length + h.memory.partial.length > 0);
	const cell = (s: UsageSeries, i: number, format: (n: number) => string) => {
		const v = s.values[i];
		return v === null ? 'Unknown' : format(v) + (s.partial.includes(i) ? ', partial' : '');
	};
	// Only the last hours need no date.
	const clock = $derived((ms: number) => (h && h.cpu.values.length * h.step < 7 * 3600 && Date.now() - at(0) < 8 * 3600_000 ? formatClock(ms) : formatDayClock(ms)));
	let open = $state(false);
</script>

<div class="mt-6 mb-2 flex flex-wrap items-center gap-x-4 gap-y-2">
	<h2 class="font-semibold">Usage history</h2>
	{#if !h || h.on}
		<div role="group" aria-label="Range" class="flex flex-wrap gap-1">
			{#each presets as p (p.range)}
				<button
					type="button"
					class={[button, 'aria-pressed:border-stone-900 aria-pressed:font-medium dark:aria-pressed:border-stone-100']}
					aria-pressed={!custom && preset === p}
					onclick={() => {
						custom = false;
						if (preset !== p) show({ range: p.range });
					}}>{p.name}</button
				>
			{/each}
			<button
				type="button"
				class={[button, 'aria-pressed:border-stone-900 aria-pressed:font-medium dark:aria-pressed:border-stone-100']}
				aria-pressed={custom}
				onclick={openCustom}>Custom</button
			>
		</div>
	{/if}
</div>
{#if custom && (!h || h.on)}
	<form onsubmit={showCustom} class="mb-3 flex flex-wrap items-end gap-3 text-sm">
		<label>From <input type="datetime-local" required bind:value={from} class={field} /></label>
		<label>To <input type="datetime-local" required bind:value={to} class={field} /></label>
		<button class={button}>Show</button>
		<span class="py-1.5 text-stone-500 dark:text-stone-400">At most 15 days. Times are in {formatOffset(-new Date().getTimezoneOffset())}.</span>
	</form>
{/if}
<Problem problem={history.problem} loadedAt={h && history.loadedAt} />
{#if h && !h.on}
	<p class="text-sm text-stone-500 dark:text-stone-400">
		Usage history is off. It needs Prometheus: run <code>kt setup monitoring</code>, then start the portal with <code>--prometheus URL</code>.
	</p>
{:else if h}
	<div class={['grid gap-4 transition-opacity lg:grid-cols-2', waiting && 'opacity-50']} aria-busy={waiting}>
		<UsageChart title="CPU cores{suffix}" kind="cpu" series={h.cpu} {at} {clock} />
		<UsageChart title="RAM{suffix}" kind="memory" series={h.memory} {at} {clock} />
	</div>
	{#if h.averaged}
		<p class="mt-2 text-sm text-stone-500 dark:text-stone-400">Each value is the average of {formatSpan(h.step)}.</p>
	{/if}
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
								<th scope="row" class="text-left">{h.averaged ? clock(at(i)) : formatClock(at(i), true)}</th>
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
