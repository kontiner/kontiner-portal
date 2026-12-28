<script lang="ts">
	import { Button, Tooltip } from 'bits-ui';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import UsageCell from '#lib/UsageCell.svelte';
	import { listBoxes } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { mayApply, session } from '#lib/session.svelte.ts';
	import { boxStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';

	const list = new Polled(listBoxes);
	$effect(() => list.start());

	const boxes = $derived(list.data);
	let search = $state('');
	const shown = $derived(
		(boxes ?? []).filter((b) => b.name.includes(search.trim().toLowerCase()))
	);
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
	{#if mayApply(session.user)}<Button.Root href="/apply" class={button}>Apply manifest</Button.Root>{/if}
	<Button.Root
		onclick={() => list.load()}
		class={button}
	>
		Refresh
	</Button.Root>
</div>

<Problem problem={list.problem} loadedAt={boxes && list.loadedAt} />

{#if !boxes}
	{#if !list.problem}<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>{/if}
{:else if boxes.length === 0}
	<p class="text-sm text-stone-500 dark:text-stone-400">
		{#if session.user?.boxes}
			None of the Boxes that you may see exist: {session.user.boxes.join(', ') || 'your list is empty'}.
		{:else}
			This cluster has no Boxes yet. {#if mayApply(session.user)}Apply a manifest to create one.{:else}Create one with <code>kt apply</code>.{/if}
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
					<th scope="col" class="px-4 py-2 text-right font-medium">CPU cores</th>
					<th scope="col" class="px-4 py-2 text-right font-medium">RAM</th>
					<th scope="col" class="px-4 py-2 text-right font-medium">Revision</th>
					<th scope="col" class="px-4 py-2 font-medium">Updated</th>
				</tr>
			</thead>
			<tbody class="divide-y divide-stone-100 dark:divide-stone-800">
				{#each shown as b (b.name)}
					<tr class="align-top">
						<th scope="row" class="px-4 py-2 font-medium">
							<a href="/boxes/{b.name}" class="hover:underline">{b.name}</a>
						</th>
						<td class="px-4 py-2 whitespace-nowrap">
							<StatusDot status={boxStatus(b)} />
						</td>
						<td class="px-4 py-2 text-right tabular-nums">{b.ready}/{b.instances}</td>
						<td class="px-4 py-2 text-right tabular-nums"><UsageCell usage={b.cpu} kind="cpu" /></td>
						<td class="px-4 py-2 text-right tabular-nums"><UsageCell usage={b.memory} kind="memory" /></td>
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
								<Tooltip.Trigger class="cursor-default">{formatAgo(b.updatedAt, list.now)}</Tooltip.Trigger>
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
