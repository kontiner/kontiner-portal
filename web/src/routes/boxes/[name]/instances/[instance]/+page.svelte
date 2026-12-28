<script lang="ts">
	import { page } from '$app/state';
	import Problem from '#lib/Problem.svelte';
	import UsageHistory from '#lib/UsageHistory.svelte';
	import { getLogs } from '#lib/api.ts';
	import { follow } from '#lib/logs.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { formatDateTime } from '#lib/time.ts';

	const box = $derived(page.params.name ?? '');
	const instance = $derived(page.params.instance ?? '');
	// Another instance starts afresh, so one never shows another's lines.
	const logs = $derived.by(() => {
		const [inBox, of] = [box, instance];
		return new Polled(
			follow((cursor, signal) => getLogs(inBox, of, cursor, signal)),
			2000
		);
	});
	$effect(() => logs.start());

	let view = $state<HTMLElement>();
	/** Keeps the newest line in view until the reader scrolls up. */
	let atEnd = $state(true);
	$effect(() => {
		if (logs.data && view && atEnd) view.scrollTop = view.scrollHeight;
	});

	const colors: Record<string, string> = {
		stderr: 'text-red-700 dark:text-red-400',
		event: 'text-teal-700 dark:text-teal-400'
	};
</script>

<svelte:head><title>{instance} · {box} · Kontiner Portal</title></svelte:head>

<nav aria-label="Breadcrumb" class="text-sm text-stone-500 dark:text-stone-400">
	<a href="/" class="hover:underline">Boxes</a> /
	<a href="/boxes/{box}" class="hover:underline">{box}</a>
</nav>
<h1 class="mt-1 mb-4 text-xl font-semibold break-all">{instance}</h1>

{#if !logs.gone}
	<UsageHistory of={{ box, instance }} />
	<h2 class="mt-6 mb-2 font-semibold">Logs</h2>
{/if}

<Problem problem={logs.problem} loadedAt={logs.data && logs.loadedAt} />

{#if logs.data?.length}
	<!-- Focusable, so that the keyboard can scroll it. -->
	<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
	<div
		bind:this={view}
		onscroll={() => {
			if (view) atEnd = view.scrollHeight - view.scrollTop - view.clientHeight < 20;
		}}
		role="region"
		aria-label="Log lines"
		tabindex="0"
		class="h-[70vh] overflow-auto rounded-lg border border-stone-200 bg-white p-3 font-mono text-xs dark:border-stone-800 dark:bg-stone-900"
	>
		{#each logs.data as l (l.key)}
			{#if l.gap}<p class="my-1 text-stone-500 dark:text-stone-400">Some lines are missing here: there were too many at once.</p>{/if}
			<p class="flex gap-3">
				<span class="shrink-0 text-stone-500 dark:text-stone-400">{l.time ? formatDateTime(l.time) : ''}</span>
				<span class="whitespace-pre-wrap break-all {colors[l.stream] ?? ''}">{l.text}</span>
			</p>
		{/each}
	</div>
	<p class="mt-2 text-sm text-stone-500 dark:text-stone-400">
		New lines appear every few seconds.{#if !atEnd} Scroll to the end to follow them.{/if}
	</p>
{:else if logs.data}
	<p class="text-sm text-stone-500 dark:text-stone-400">This instance has not logged anything yet.</p>
{:else if !logs.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
