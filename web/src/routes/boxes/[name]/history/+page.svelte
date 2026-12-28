<script lang="ts">
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import BoxTabs from '#lib/BoxTabs.svelte';
	import CompareForm from '#lib/CompareForm.svelte';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import Table from '#lib/Table.svelte';
	import { getHistory } from '#lib/api.ts';
	import { comparePath, describe, how, result, who } from '#lib/history.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';

	const name = $derived(page.params.name ?? '');
	const before = $derived(page.url.searchParams.get('before') ?? '');
	// Another Box or page starts afresh.
	const history = $derived.by(() => {
		const [box, from] = [name, before];
		return new Polled((signal) => getHistory(box, from, signal));
	});
	$effect(() => history.start());

	// At first, the two newest revisions of the page.
	const newest = $derived(history.data?.items[0]?.revision);
	const second = $derived(history.data?.items[1]?.revision);
	const items = $derived(history.data?.items.map((r) => ({ ...r, id: String(r.revision) })));
</script>

<svelte:head><title>History · {name} · Kontiner Portal</title></svelte:head>

<a href="/" class="text-sm text-stone-500 hover:underline dark:text-stone-400">Boxes</a>
<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold break-all">{name}</h1>
	<Button.Root onclick={() => history.load()} class={[button, 'ml-auto']}>Refresh</Button.Root>
</div>
<BoxTabs box={name} />

<Problem problem={history.problem} loadedAt={items && history.loadedAt} />

{#if items}
	{#if newest && newest > 1}<CompareForm box={name} from={second} to={newest} />{/if}
	<Table
		title="Revisions"
		empty={before ? 'There are no older revisions.' : 'This Box has no revisions.'}
		columns={['Revision', 'Time', 'Who', 'How', 'What changed', 'Result']}
		{items}
	>
		{#snippet row(r)}
			<th scope="row" class="whitespace-nowrap">
				{r.revision}
				{#if r.current}<small>Current</small>{/if}
				{#if r.lastSucceeded}<small>Last good</small>{/if}
				{#if newest && r.revision < newest}
					<small><a href={comparePath(name, r.revision, newest)} class="underline">Compare with {newest}</a></small>
				{/if}
			</th>
			<td class="whitespace-nowrap">
				{formatDateTime(r.createdAt)}<small>{formatAgo(r.createdAt, history.now)}</small>
			</td>
			<td class="min-w-32 wrap-break-word">{who(r.caller)}</td>
			<td class="whitespace-nowrap">{how(r)}</td>
			<td class="min-w-64 wrap-anywhere">
				{#each r.changes as c (c.kind + '/' + c.name)}
					<div>{describe(c)}</div>
				{:else}
					Nothing that runs
				{/each}
			</td>
			<td>
				<span class="whitespace-nowrap"><StatusDot status={result(r.phase)} /></span>
				{#if r.reason}<small class="min-w-40 wrap-anywhere">{r.reason}</small>{/if}
			</td>
		{/snippet}
	</Table>
	<nav aria-label="Pages" class="mt-4 flex gap-3">
		{#if before}<a href="/boxes/{name}/history" class={button}>Newest</a>{/if}
		{#if history.data?.next}<a href="/boxes/{name}/history?before={history.data.next}" class={button}>Older</a>{/if}
	</nav>
{:else if !history.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
