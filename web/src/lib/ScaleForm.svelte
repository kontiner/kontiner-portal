<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { ApiError, getOperation, scaleWorkload, type Operation, type WorkloadDetail } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { button, field } from '#lib/styles.ts';

	let { workload, onclose }: { workload: Polled<WorkloadDetail>; onclose: () => void } = $props();

	// What the user decides on. The page goes on loading behind the form, but a
	// change by someone else must not slip in unseen.
	// svelte-ignore state_referenced_locally
	let seen = $state.raw(workload.data!);
	// svelte-ignore state_referenced_locally
	let replicas = $state<number | null>(seen.replicas);
	let problem = $state('');
	let busy = $state(false);
	/** The change that was made, and its operation. */
	let made = $state.raw<{ from: number; to: number; operation: Polled<Operation> }>();

	const result = $derived(made?.operation.data);
	const failed = $derived(result?.done && result.phase !== 'Succeeded');

	$effect(() => made?.operation.start());
	$effect(() => {
		if (result?.done) workload.load();
	});

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (replicas === null) return;
		const [{ box, name, replicas: from, revision }, to] = [seen, replicas];
		problem = '';
		busy = true;
		try {
			const id = await scaleWorkload(box, name, to, revision);
			let last: Operation | undefined; // once done, it is not asked for again
			const operation = new Polled(async (signal) => {
				if (!last?.done) last = await getOperation(box, id, signal);
				return last;
			}, 2000);
			made = { from, to, operation };
			workload.load();
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
			if (err instanceof ApiError && err.code === 'box_changed') await look();
		} finally {
			busy = false;
		}
	}

	/** Takes the workload as it is now, for the user to decide on again. */
	async function look() {
		await workload.load();
		if (workload.data) seen = workload.data;
	}

	async function changeBack() {
		const from = made!.from;
		busy = true;
		await look();
		busy = false;
		replicas = from;
		problem = '';
		made = undefined;
	}
</script>

{#if made}
	<div class="flex flex-col gap-4 text-sm">
		<div role="status">
			{#if !result?.done}
				<p>Changing from {made.from} to {made.to}… You can close this: the change goes on.</p>
			{:else if failed}
				<p class="text-red-700 dark:text-red-400">
					The change from {made.from} to {made.to} {result.phase === 'Aborted' ? 'was aborted' : 'failed'}{result.reason ? `: ${result.reason}` : '.'}
				</p>
			{:else}
				<p>Changed from {made.from} to {made.to}.</p>
			{/if}
		</div>
		{#if made.operation.problem && !result?.done}
			<p role="alert" class="text-red-700 dark:text-red-400">{made.operation.problem}</p>
		{/if}
		{#if !failed}
			<div>
				<p>The next apply from Git can replace this. To keep it, set in the manifest of Workload {seen.name}:</p>
				<pre class="mt-2 overflow-x-auto rounded-md bg-stone-100 px-3 py-2 select-all dark:bg-stone-800">spec:
  replicas: {made.to}</pre>
			</div>
		{/if}
		<div class="flex justify-end gap-3">
			{#if failed}<Button.Root onclick={changeBack} disabled={busy} class={button}>Change back to {made.from}</Button.Root>{/if}
			<Button.Root onclick={onclose} class={button}>Close</Button.Root>
		</div>
	</div>
{:else}
	<form onsubmit={submit} class="flex flex-col gap-4 text-sm">
		<div>
			<Label.Root for="replicas" class="mb-1 block">Replicas</Label.Root>
			<input id="replicas" type="number" min="0" max="1000" step="1" required bind:value={replicas} class={field} />
			<p class="mt-1 text-stone-500 dark:text-stone-400">Now {seen.replicas}, in revision {seen.revision} of the Box.</p>
		</div>
		{#if replicas === 0}<p class="text-amber-700 dark:text-amber-400">With 0 replicas, nothing of this workload runs.</p>{/if}
		<p class="text-stone-500 dark:text-stone-400">
			If this workload scales by its CPU use, as most do by default, Kontiner can change the number again.
		</p>
		{#if problem}<p role="alert" class="text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root type="button" onclick={onclose} class={button}>Cancel</Button.Root>
			<Button.Root type="submit" disabled={busy || replicas === null || replicas === seen.replicas} class={button}>Change</Button.Root>
		</div>
	</form>
{/if}
