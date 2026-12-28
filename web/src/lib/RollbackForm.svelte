<script lang="ts">
	import { Button } from 'bits-ui';
	import { ApiError, getBox, getComparison, rollBack, type Comparison, type Operation } from '#lib/api.ts';
	import { describe } from '#lib/history.ts';
	import { follow } from '#lib/operation.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import { button } from '#lib/styles.ts';
	import { formatDateTime } from '#lib/time.ts';

	let { box, to, onchange, onclose }: { box: string; to: number; onchange: () => void; onclose: () => void } = $props();

	/** The Box's revision, and what differs in it: what the user decides on. */
	let seen = $state.raw<{ revision: number; comparison?: Comparison }>();
	let problem = $state('');
	let busy = $state(false);
	let made = $state.raw<{ overlapped: boolean; operation: Polled<Operation> }>();

	const result = $derived(made?.operation.data);
	const failed = $derived(result?.done && result.phase !== 'Succeeded');
	const message = (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.');

	$effect(() => made?.operation.start());
	$effect(() => {
		if (result?.done) onchange();
	});

	async function look() {
		const { revision } = await getBox(box);
		if (revision <= to) throw new Error(`The Box is at revision ${revision} now.`);
		try {
			seen = { revision, comparison: await getComparison(box, String(to), String(revision)) };
		} catch (err) {
			seen = { revision }; // such as too many revisions between them
			throw err;
		}
	}
	$effect(() => {
		look().catch((err) => (problem = message(err)));
	});

	async function confirm() {
		if (!seen) return;
		problem = '';
		busy = true;
		try {
			const { operation, overlapped } = await rollBack(box, to, seen.revision);
			made = { overlapped, operation: follow(box, operation) };
			onchange();
		} catch (err) {
			problem = message(err);
			if (err instanceof ApiError && err.code === 'box_changed') {
				seen = undefined;
				await look().catch((err) => (problem = message(err)));
			}
		} finally {
			busy = false;
		}
	}
</script>

<div class="flex flex-col gap-4 text-sm">
	{#if made}
		<div role="status">
			{#if !result?.done}
				<p>Rolling back to revision {to}… You can close this: the rollback goes on.</p>
			{:else if failed}
				<p class="wrap-anywhere text-red-700 dark:text-red-400">
					The rollback {result.phase === 'Aborted' ? 'was aborted' : 'failed'}{result.reason ? `: ${result.reason}` : '.'}
				</p>
			{:else}
				<p>The Box has the content of revision {to} again, as a new revision.</p>
			{/if}
		</div>
		{#if made.overlapped}
			<p class="text-amber-700 dark:text-amber-400">
				Someone else changed the Box a moment before, and the rollback replaced that change too. See the history.
			</p>
		{/if}
		{#if made.operation.problem && !result?.done}
			<p role="alert" class="text-red-700 dark:text-red-400">{made.operation.problem}</p>
		{/if}
		{#if !failed}<p>The next apply from Git replaces it. To keep it, change the manifest too.</p>{/if}
		<div class="flex justify-end"><Button.Root onclick={onclose} class={button}>Close</Button.Root></div>
	{:else}
		{#if seen?.comparison}
			<p>
				From revision {seen.revision}, the current one, to {to} of {formatDateTime(seen.comparison.from.createdAt)}. This undoes in the whole Box:
			</p>
			<ul class="flex max-h-60 list-disc flex-col gap-1 overflow-y-auto pl-5 wrap-anywhere">
				{#each seen.comparison.changes as c (c.kind + '/' + c.name)}
					<li>{describe(c)}</li>
				{:else}
					<li>Nothing that runs</li>
				{/each}
			</ul>
		{:else if !seen && !problem}
			<p class="text-stone-500 dark:text-stone-400">Loading…</p>
		{/if}
		<p class="text-stone-500 dark:text-stone-400">
			The contents of Configs, Secrets, and volumes stay as they are now. A workload that scales by its CPU use can keep its number of replicas.
		</p>
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root onclick={onclose} class={button}>Cancel</Button.Root>
			<Button.Root onclick={confirm} disabled={busy || !seen} class={button}>Roll back</Button.Root>
		</div>
	{/if}
</div>
