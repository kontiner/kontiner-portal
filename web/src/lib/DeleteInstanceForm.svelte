<script lang="ts">
	import { Button } from 'bits-ui';
	import { deleteInstance, type Operation } from '#lib/api.ts';
	import { follow } from '#lib/operation.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import { button } from '#lib/styles.ts';

	interface Props {
		box: string;
		workload: string;
		id: string;
		/** The instances may have changed. */
		onchange: () => void;
		onclose: () => void;
	}
	let { box, workload, id, onchange, onclose }: Props = $props();

	let problem = $state('');
	let busy = $state(false);
	let accepted = $state(false);
	let operation = $state.raw<Polled<Operation>>(); // none when a change in progress does it

	const result = $derived(operation?.data);
	const failed = $derived(result?.done && result.phase !== 'Succeeded');

	$effect(() => operation?.start());
	$effect(() => {
		if (result?.done) onchange();
	});

	async function confirm() {
		problem = '';
		busy = true;
		try {
			const started = await deleteInstance(box, workload, id);
			if (started.operation) operation = follow(box, started.operation);
			accepted = true;
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		} finally {
			busy = false;
			onchange();
		}
	}
</script>

<div class="flex flex-col gap-4 text-sm">
	<dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 [&_dd]:break-all [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400">
		<dt>Box</dt><dd>{box}</dd>
		<dt>Workload</dt><dd>{workload}</dd>
		<dt>Instance</dt><dd>{id}</dd>
	</dl>
	{#if accepted}
		<div role="status">
			{#if !operation}
				<p>Accepted. A change of this Box is in progress, and it replaces this instance too.</p>
			{:else if !result?.done}
				<p>Replacing it… You can close this: the change goes on.</p>
			{:else if failed}
				<p class="wrap-anywhere text-red-700 dark:text-red-400">
					The change {result.phase === 'Aborted' ? 'was aborted' : 'failed'}{result.reason ? `: ${result.reason}` : '.'}
				</p>
			{:else}
				<p>Deleted. A new instance has taken its place.</p>
			{/if}
		</div>
		{#if operation?.problem && !result?.done}
			<p role="alert" class="text-red-700 dark:text-red-400">{operation.problem}</p>
		{/if}
		<div class="flex justify-end"><Button.Root onclick={onclose} class={button}>Close</Button.Root></div>
	{:else}
		<p>Kontiner puts a new instance with the same image and settings in its place.</p>
		<p class="text-stone-500 dark:text-stone-400">
			The new instance is normally ready before this one stops. An instance with a volume stops first, so it is down for a moment.
		</p>
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root onclick={onclose} class={button}>Cancel</Button.Root>
			<Button.Root onclick={confirm} disabled={busy} class={button}>Delete</Button.Root>
		</div>
	{/if}
</div>
