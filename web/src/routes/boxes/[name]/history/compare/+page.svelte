<script lang="ts">
	import { page } from '$app/state';
	import CompareForm from '#lib/CompareForm.svelte';
	import Problem from '#lib/Problem.svelte';
	import { getComparison } from '#lib/api.ts';
	import { describe, who } from '#lib/history.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { formatDateTime } from '#lib/time.ts';

	const name = $derived(page.params.name ?? '');
	const from = $derived(page.url.searchParams.get('from') ?? '');
	const to = $derived(page.url.searchParams.get('to') ?? '');
	// Revisions do not change, but the user's access can.
	const comparison = $derived.by(() => {
		const [box, a, b] = [name, from, to];
		return new Polled((signal) => getComparison(box, a, b, signal), 30_000);
	});
	$effect(() => comparison.start());

	const c = $derived(comparison.data);
	const unsure = $derived(c?.changes.some((x) => x.maybe || x.fields.some((f) => f.maybe)));
</script>

<svelte:head><title>Revisions {from} and {to} · {name} · Kontiner Portal</title></svelte:head>

<nav aria-label="Breadcrumb" class="text-sm text-stone-500 dark:text-stone-400">
	<a href="/" class="hover:underline">Boxes</a> /
	<a href="/boxes/{name}" class="hover:underline">{name}</a> /
	<a href="/boxes/{name}/history" class="hover:underline">History</a>
</nav>
<h1 class="mt-1 mb-4 text-xl font-semibold break-all">Revisions {from} and {to}</h1>

{#if !comparison.gone}
	<div class="mb-6">
		{#key page.url.search}<CompareForm box={name} from={Number(from) || undefined} to={Number(to) || undefined} />{/key}
	</div>
{/if}
<Problem problem={comparison.problem} loadedAt={c && comparison.loadedAt} />

{#if c}
	<dl class="mb-6 flex flex-wrap gap-x-10 gap-y-3 text-sm [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400">
		{#each [c.from, c.to] as r (r.revision)}
			<div><dt>Revision {r.revision}</dt><dd>{formatDateTime(r.createdAt)}, {who(r.caller)}</dd></div>
		{/each}
	</dl>
	<h2 class="mb-2 font-semibold">What is different in revision {c.to.revision}</h2>
	<ul class="flex flex-col gap-1 text-sm wrap-anywhere">
		{#each c.changes as x (x.kind + '/' + x.name)}
			<li>{describe(x)}</li>
		{:else}
			<li>Nothing that runs</li>
		{/each}
	</ul>
	{#if unsure}
		<p class="mt-4 text-sm text-stone-500 dark:text-stone-400">
			“Maybe the same again” changed more than once between the two revisions. Its values are not shown, so the portal cannot tell whether it
			is back to what it was.
		</p>
	{/if}
{:else if !comparison.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
