<script lang="ts">
	import { Button, Tooltip } from 'bits-ui';
	import { listBoxes, type Box } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { button } from '#lib/styles.ts';
	import { boxStatus, type Tone } from '#lib/status.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';

	const refreshEvery = 5000;

	let boxes = $state<Box[]>();
	let problem = $state('');
	let loadedAt = $state('');
	let now = $state(Date.now());
	let search = $state('');

	const shown = $derived(
		(boxes ?? [])
			.filter((b) => b.name.includes(search.trim().toLowerCase()))
			.map((b) => ({ ...b, status: boxStatus(b) }))
	);

	const tones: Record<Tone, string> = {
		good: 'bg-teal-600',
		busy: 'bg-amber-500',
		bad: 'bg-red-600'
	};

	async function load(signal?: AbortSignal) {
		try {
			boxes = await listBoxes(signal);
			loadedAt = new Date().toISOString();
			problem = '';
		} catch (err) {
			if (signal?.aborted) return;
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		}
		now = Date.now();
	}

	$effect(() => {
		const stop = new AbortController();
		let timer: ReturnType<typeof setTimeout>;
		// The next request starts only after the last one ended.
		const loop = async () => {
			if (!document.hidden) await load(stop.signal);
			if (!stop.signal.aborted) timer = setTimeout(loop, refreshEvery);
		};
		loop();
		return () => {
			stop.abort();
			clearTimeout(timer);
		};
	});
</script>

<svelte:head><title>Boxes · Kontiner Portal</title></svelte:head>

<div class="mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold">Boxes</h1>
	{#if boxes}<span class="text-sm text-stone-500 dark:text-stone-400">{boxes.length}</span>{/if}
	<input
		type="search"
		bind:value={search}
		placeholder="Search by name"
		aria-label="Search Boxes by name"
		class="ml-auto w-56 rounded-md border border-stone-300 bg-white px-3 py-1.5 text-sm dark:border-stone-700 dark:bg-stone-900"
	/>
	<Button.Root
		onclick={() => load()}
		class={button}
	>
		Refresh
	</Button.Root>
</div>

{#if problem}
	<p
		role="alert"
		class="mb-4 rounded-md border border-red-300 bg-red-50 px-3 py-2 text-sm text-red-900 dark:border-red-900 dark:bg-red-950 dark:text-red-100"
	>
		{problem}
		{#if boxes}The list below is from {formatDateTime(loadedAt)}.{/if}
	</p>
{/if}

{#if !boxes}
	{#if !problem}<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>{/if}
{:else if boxes.length === 0}
	<p class="text-sm text-stone-500 dark:text-stone-400">
		{#if session.user?.boxes}
			None of the Boxes that you may see exist: {session.user.boxes.join(', ') || 'your list is empty'}.
		{:else}
			This cluster has no Boxes yet. Create one with <code>kt apply</code>.
		{/if}
	</p>
{:else if shown.length === 0}
	<p class="text-sm text-stone-500 dark:text-stone-400">No Box has “{search.trim()}” in its name.</p>
{:else}
	<div
		class="overflow-x-auto rounded-lg border border-stone-200 bg-white dark:border-stone-800 dark:bg-stone-900"
	>
		<table class="w-full text-left text-sm">
			<thead class="border-b border-stone-200 text-stone-500 dark:border-stone-800 dark:text-stone-400">
				<tr>
					<th scope="col" class="px-4 py-2 font-medium">Name</th>
					<th scope="col" class="px-4 py-2 font-medium">Status</th>
					<th scope="col" class="px-4 py-2 text-right font-medium">Ready</th>
					<th scope="col" class="px-4 py-2 text-right font-medium">Revision</th>
					<th scope="col" class="px-4 py-2 font-medium">Updated</th>
				</tr>
			</thead>
			<tbody class="divide-y divide-stone-100 dark:divide-stone-800">
				{#each shown as b (b.name)}
					<tr>
						<th scope="row" class="px-4 py-2 font-medium">{b.name}</th>
						<td class="px-4 py-2 whitespace-nowrap">
							<span class="mr-2 inline-block size-2 rounded-full {tones[b.status.tone]}"></span
							>{b.status.label}
						</td>
						<td class="px-4 py-2 text-right tabular-nums">{b.ready}/{b.instances}</td>
						<td class="px-4 py-2 text-right tabular-nums">
							{b.revision}
							{#if b.lastSucceededRevision !== b.revision}
								<span class="block text-xs text-stone-500 dark:text-stone-400">
									last good: {b.lastSucceededRevision || 'none'}
								</span>
							{/if}
						</td>
						<td class="px-4 py-2 whitespace-nowrap">
							<Tooltip.Root>
								<Tooltip.Trigger class="cursor-default">{formatAgo(b.updatedAt, now)}</Tooltip.Trigger>
								<Tooltip.Portal>
									<Tooltip.Content
										sideOffset={6}
										class="rounded-md bg-stone-900 px-2 py-1 text-xs text-white dark:bg-stone-100 dark:text-stone-900"
									>
										{formatDateTime(b.updatedAt)}
									</Tooltip.Content>
								</Tooltip.Portal>
							</Tooltip.Root>
						</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}
