<script lang="ts">
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import BoxTabs from '#lib/BoxTabs.svelte';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import Table from '#lib/Table.svelte';
	import { getBox } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { eventStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';

	const name = $derived(page.params.name ?? '');
	// Another name starts afresh, so one Box never shows another's events.
	const box = $derived.by(() => {
		const of = name;
		return new Polled((signal) => getBox(of, signal));
	});
	$effect(() => box.start());
	// The whole list is new after each load, so nothing is there twice.
	const items = $derived(box.data?.events.map((e, i) => ({ ...e, id: String(i) })));
</script>

<svelte:head><title>Recent events · {name} · Kontiner Portal</title></svelte:head>

<a href="/" class="text-sm text-stone-500 hover:underline dark:text-stone-400">Boxes</a>
<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold break-all">{name}</h1>
	<Button.Root onclick={() => box.load()} class={[button, 'ml-auto']}>Refresh</Button.Root>
</div>
<BoxTabs box={name} />

<Problem problem={box.problem} loadedAt={items && box.loadedAt} />

{#if items}
	<Table title="Recent events" empty="Nothing has happened to this Box recently." columns={['Event', 'Time']} {items}>
		{#snippet row(e)}
			<td class="min-w-52 wrap-anywhere"><StatusDot status={eventStatus(e)} />{#if e.message !== e.type}<small>{e.message}</small>{/if}</td>
			<td>{formatDateTime(e.time)}<small>{formatAgo(e.time, box.now)}</small></td>
		{/snippet}
	</Table>
{:else if !box.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
