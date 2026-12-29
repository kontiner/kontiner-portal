<script lang="ts">
	import { Button } from 'bits-ui';
	import { abortMigration, getMigration, type Migration } from '#lib/api.ts';
	import { canAbort, migrationStep, volumeProgress } from '#lib/migrate.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { button } from '#lib/styles.ts';

	let { box, operation, onchange }: { box: string; operation: string; onchange: () => void } = $props();

	let last: Migration | undefined; // once done, it is not asked for again
	const migration = new Polled(async (signal) => {
		if (!last?.done) last = await getMigration(box, operation, signal);
		return last;
	}, 2000);
	$effect(() => migration.start());
	const m = $derived(migration.data);
	$effect(() => {
		if (m?.done) onchange();
	});

	let problem = $state('');
	let busy = $state(false);

	async function abort() {
		problem = '';
		busy = true;
		try {
			await abortMigration(box, operation);
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		} finally {
			busy = false;
			migration.load();
		}
	}
</script>

{#snippet link(id: string)}<a href="/boxes/{box}/instances/{id}" class="break-all underline">{id}</a>{/snippet}

<section aria-label="Migration" class="mb-6 flex max-w-2xl flex-col gap-3 rounded-lg border border-stone-200 p-4 text-sm dark:border-stone-800">
	{#if m}
		<h2 class="font-semibold">Migration from {m.from} to {m.to}</h2>
		<div role="status">
			{#if !m.done}
				<p>{migrationStep(m)}</p>
				<p class="text-stone-500 dark:text-stone-400">You can close this page: the migration goes on.</p>
			{:else if m.phase === 'Succeeded'}
				<p>Done. {#if m.newInstance}{@render link(m.newInstance)} is ready on {m.to}.{/if}</p>
			{:else}
				<p class="wrap-anywhere text-red-700 dark:text-red-400">
					The migration {m.phase === 'Aborted' ? 'was aborted' : 'failed'}{m.reason ? `: ${m.reason}` : ''}.
				</p>
				{#if m.restarted}<p>The instance on {m.from} is now {@render link(m.restarted)}.</p>{/if}
				<p>Resolve the cause, then migrate again. If no instance is ready, restart the workload on the page of <a href="/boxes/{box}" class="underline">{box}</a>.</p>
			{/if}
		</div>
		{#if m.volumes.length}
			<ul class="flex flex-col gap-2">
				{#each m.volumes as v (v.name)}
					{const at = $derived(volumeProgress(v))}
					<li>
						<span class="flex justify-between gap-3"><span class="break-all">{v.name}</span><span class="text-stone-500 dark:text-stone-400">{at.text}</span></span>
						<progress value={at.part} max="1" aria-label="Volume {v.name}" class="h-2 w-full accent-teal-700"></progress>
					</li>
				{/each}
			</ul>
		{/if}
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		{#if canAbort(m)}
			<div><Button.Root onclick={abort} disabled={busy} class={button}>Abort migration</Button.Root></div>
		{/if}
	{:else if !migration.problem}
		<p class="text-stone-500 dark:text-stone-400">Loading…</p>
	{/if}
	{#if migration.problem && !m?.done}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{migration.problem}</p>{/if}
</section>
