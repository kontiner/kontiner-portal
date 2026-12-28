<script lang="ts">
	import { Button } from 'bits-ui';
	import { ApiError, restartWorkload, type Operation, type WorkloadDetail } from '#lib/api.ts';
	import { follow } from '#lib/operation.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import { button } from '#lib/styles.ts';

	let { workload, onclose }: { workload: Polled<WorkloadDetail>; onclose: () => void } = $props();

	// What the user decides on, as in ScaleForm.
	// svelte-ignore state_referenced_locally
	let seen = $state.raw(workload.data!);
	let problem = $state('');
	let busy = $state(false);
	let operation = $state.raw<Polled<Operation>>();

	const result = $derived(operation?.data);
	const failed = $derived(result?.done && result.phase !== 'Succeeded');

	$effect(() => operation?.start());
	$effect(() => {
		if (result?.done) workload.load();
	});

	async function confirm() {
		problem = '';
		busy = true;
		try {
			const started = await restartWorkload(seen.box, seen.name, seen.revision);
			operation = follow(seen.box, started.operation);
			workload.load();
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
			if (err instanceof ApiError && err.code === 'box_changed') {
				await workload.load();
				if (workload.data) seen = workload.data;
			}
		} finally {
			busy = false;
		}
	}
</script>

<div class="flex flex-col gap-4 text-sm">
	{#if operation}
		<div role="status">
			{#if !result?.done}
				<p>Restarting… You can close this: the restart goes on.</p>
			{:else if failed}
				<p class="wrap-anywhere text-red-700 dark:text-red-400">
					The restart {result.phase === 'Aborted' ? 'was aborted' : 'failed'}{result.reason ? `: ${result.reason}` : '.'}
				</p>
			{:else}
				<p>Restarted. Every instance is new.</p>
			{/if}
		</div>
		{#if operation.problem && !result?.done}
			<p role="alert" class="text-red-700 dark:text-red-400">{operation.problem}</p>
		{/if}
		<div class="flex justify-end"><Button.Root onclick={onclose} class={button}>Close</Button.Root></div>
	{:else}
		<p>
			Replaces {seen.replicas === 1 ? 'its instance with a new one' : `all ${seen.replicas} instances with new ones, step by step`}. The image and settings stay as they are in revision {seen.revision} of the Box.
		</p>
		<p class="text-stone-500 dark:text-stone-400">
			A new instance is normally ready before an old one stops. An instance with a volume stops first, so it is down for a moment.
		</p>
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root onclick={onclose} class={button}>Cancel</Button.Root>
			<Button.Root onclick={confirm} disabled={busy || seen.replicas === 0} class={button}>Restart</Button.Root>
		</div>
	{/if}
</div>
