<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import BoxTabs from '#lib/BoxTabs.svelte';
	import CompareForm from '#lib/CompareForm.svelte';
	import Dialog from '#lib/Dialog.svelte';
	import Problem from '#lib/Problem.svelte';
	import RollbackForm from '#lib/RollbackForm.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import Table from '#lib/Table.svelte';
	import { getHistory } from '#lib/api.ts';
	import { comparePath, describe, filters, historyPath, historyQuery, how, result, who } from '#lib/history.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { mayChange, session } from '#lib/session.svelte.ts';
	import { button, field } from '#lib/styles.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';

	const name = $derived(page.params.name ?? '');
	const params = $derived(page.url.searchParams);
	const before = $derived(params.get('before') ?? '');
	const filtered = $derived(filters.some((f) => params.get(f)));
	// Another Box or page starts afresh.
	const history = $derived.by(() => {
		const [box, query] = [name, historyQuery(params)];
		// A filter can make the server look through many revisions.
		return new Polled((signal) => getHistory(box, query, signal), filtered ? 30_000 : 5000);
	});
	$effect(() => history.start());

	// At first, the two newest revisions of the page.
	const newest = $derived(history.data?.items[0]?.revision);
	const second = $derived(history.data?.items[1]?.revision);
	const items = $derived(history.data?.items.map((r) => ({ ...r, id: String(r.revision) })));

	let target = $state<number>(); // the revision to return to
	$effect(() => {
		void name; // another Box closes the dialog of this one
		target = undefined;
	});

	function filter(e: SubmitEvent & { currentTarget: HTMLFormElement }) {
		e.preventDefault();
		const chosen = [...new FormData(e.currentTarget)].map(([k, v]) => [k, String(v).trim()]);
		goto(historyPath(name, new URLSearchParams(chosen)));
	}
</script>

<svelte:head><title>History · {name} · Kontiner Portal</title></svelte:head>

<a href="/" class="text-sm text-stone-500 hover:underline dark:text-stone-400">Boxes</a>
<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold break-all">{name}</h1>
	<Button.Root onclick={() => history.load()} class={[button, 'ml-auto']}>Refresh</Button.Root>
</div>
<BoxTabs box={name} />

<Problem problem={history.problem} loadedAt={items && history.loadedAt} />

{#if !history.gone}
	{#key params.toString()}
		<form onsubmit={filter} aria-label="Filter" class="mb-4 flex flex-wrap items-end gap-3 text-sm">
			<label>From <input type="date" name="since" value={params.get('since')} class={field} /></label>
			<label>To <input type="date" name="until" value={params.get('until')} class={field} /></label>
			<label>Who <input name="who" value={params.get('who')} autocomplete="off" autocapitalize="none" class={field} /></label>
			<label>
				Result
				<select name="result" value={params.get('result') ?? ''} class={field}>
					<option value="">Any</option>
					<option value="succeeded">Succeeded</option>
					<option value="failed">Failed</option>
					<option value="aborted">Aborted</option>
					<option value="progress">In progress</option>
					<option value="unknown">Unknown</option>
				</select>
			</label>
			<label class="flex items-center gap-2 py-1.5">
				<input type="checkbox" name="autoscaler" value="show" checked={params.get('autoscaler') === 'show'} /> Show the autoscaler’s
			</label>
			<button class={button}>Filter</button>
			{#if filtered}<a href="/boxes/{name}/history" class={button}>Clear</a>{/if}
		</form>
	{/key}
{/if}
{#if items}
	{#if newest && newest > 1}<CompareForm box={name} from={second} to={newest} />{/if}
	<Table
		title="Revisions"
		empty={history.data?.next
			? `None of the revisions from ${history.data.next} on match. Older ones may.`
			: filtered
				? 'No revisions match.'
				: before
					? 'There are no older revisions.'
					: 'There are no revisions, or only the autoscaler’s.'}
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
				{#if !r.current && mayChange(session.user, name)}
					<small><button onclick={() => (target = r.revision)} class="underline" aria-label="Roll back to revision {r.revision}">Roll back to this</button></small>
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
		{#if before}<a href={historyPath(name, params)} class={button}>Newest</a>{/if}
		{#if history.data?.next}<a href={historyPath(name, params, history.data.next)} class={button}>Older</a>{/if}
	</nav>
{:else if !history.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}

<Dialog bind:open={() => target !== undefined, (open) => { if (!open) target = undefined; }} title="Roll {name} back to revision {target}?">
	{#key target}
		{#if target !== undefined}
			<RollbackForm box={name} to={target} onchange={() => history.load()} onclose={() => (target = undefined)} />
		{/if}
	{/key}
</Dialog>
