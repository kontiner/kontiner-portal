<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Button, Tooltip } from 'bits-ui';
	import Pager from '#lib/Pager.svelte';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import UsageCell from '#lib/UsageCell.svelte';
	import { listBoxes } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { mayApply, session } from '#lib/session.svelte.ts';
	import { nextOrder, type BoxColumn, type Order } from '#lib/sort.ts';
	import { boxStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';

	// The address holds what is shown, so a reload and the way back from a Box
	// come to the same page.
	const asked = $derived(page.url.searchParams.get('search') ?? '');
	const order = $derived<Order>({
		column: (page.url.searchParams.get('sort') ?? 'name') as BoxColumn, // the server refuses another
		down: page.url.searchParams.get('down') === 'true'
	});
	const number = $derived(Number(page.url.searchParams.get('page')) || 1);
	function show(next: { search?: string; order?: Order; page?: number }) {
		const to = { search: asked, order, page: 1, ...next }; // another search or order starts at the first page
		const q = new URLSearchParams();
		if (to.search) q.set('search', to.search);
		if (to.order.column !== 'name' || to.order.down) q.set('sort', to.order.column);
		if (to.order.down) q.set('down', 'true');
		if (to.page > 1) q.set('page', String(to.page));
		return goto(q.size ? `/?${q}` : '/', { replace: true, reset: false });
	}

	const list = new Polled((signal) => listBoxes({ search: asked, order, page: number }, signal));
	$effect(() => {
		void [asked, order.column, order.down, number]; // each change loads at once
		return list.start();
	});

	const boxes = $derived(list.data);
	// svelte-ignore state_referenced_locally
	let search = $state(asked);
	let typing: ReturnType<typeof setTimeout> | undefined;
	function type() {
		clearTimeout(typing);
		typing = setTimeout(() => {
			typing = undefined;
			show({ search: search.trim() });
		}, 200);
	}
	$effect(() => {
		if (!typing) search = asked; // such as after a click on Boxes in the menu
	});
	$effect(() => () => clearTimeout(typing)); // else it would leave the next page
	const sortOf = (column: BoxColumn) => (order.column !== column ? undefined : order.down ? 'descending' : 'ascending');
	const columns: { column: BoxColumn; title: string; numeric?: boolean }[] = [
		{ column: 'name', title: 'Name' },
		{ column: 'status', title: 'Status' },
		{ column: 'ready', title: 'Ready', numeric: true },
		{ column: 'cpu', title: 'CPU cores', numeric: true },
		{ column: 'memory', title: 'RAM', numeric: true },
		{ column: 'revision', title: 'Revision', numeric: true },
		{ column: 'updated', title: 'Updated' }
	];
</script>

<svelte:head><title>Boxes · Kontiner Portal</title></svelte:head>

<div class="mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold">Boxes</h1>
	{#if boxes}<span class="text-sm text-stone-500 dark:text-stone-400">{boxes.all.toLocaleString('en-US')}</span>{/if}
	<input
		type="search"
		bind:value={search}
		oninput={type}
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
{:else if boxes.all === 0}
	<p class="text-sm text-stone-500 dark:text-stone-400">
		{#if session.user?.boxes}
			None of the Boxes that you may see exist: {session.user.boxes.join(', ') || 'your list is empty'}.
		{:else}
			This cluster has no Boxes yet. {#if mayApply(session.user)}Apply a manifest to create one.{:else}Create one with <code>kt apply</code>.{/if}
		{/if}
	</p>
{:else if boxes.total === 0}
	<p class="text-sm text-stone-500 dark:text-stone-400">No Box has “{asked}” in its name.</p>
{:else}
	<div
		class="overflow-x-auto rounded-lg border border-stone-200 bg-white dark:border-stone-800 dark:bg-stone-900"
	>
		<table class="w-full text-left text-sm">
			<thead class="border-b border-stone-200 text-stone-500 dark:border-stone-800 dark:text-stone-400">
				<tr>
					{#each columns as { column, title, numeric } (column)}
						<th scope="col" class={['px-4 py-2 font-medium', numeric && 'text-right']} aria-sort={sortOf(column)}>
							<button type="button" onclick={() => show({ order: nextOrder(order, column) })} class="group cursor-pointer whitespace-nowrap hover:underline">
								{title}<span aria-hidden="true" class={['ml-1 inline-block w-3', !sortOf(column) && 'opacity-0 group-hover:opacity-50 group-focus-visible:opacity-50']}
									>{sortOf(column) === 'descending' ? '↓' : '↑'}</span
								>
							</button>
						</th>
					{/each}
				</tr>
			</thead>
			<tbody class="divide-y divide-stone-100 dark:divide-stone-800">
				{#each boxes.items as b (b.name)}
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
	<Pager of={boxes} what="Boxes" onpage={(page) => show({ page })} />
{/if}
