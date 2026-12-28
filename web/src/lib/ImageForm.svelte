<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { ApiError, setImage, type Operation, type WorkloadDetail } from '#lib/api.ts';
	import { follow } from '#lib/operation.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import RollbackForm from '#lib/RollbackForm.svelte';
	import { button, field } from '#lib/styles.ts';

	let { workload, onclose }: { workload: Polled<WorkloadDetail>; onclose: () => void } = $props();

	// What the user decides on, as in ScaleForm.
	// svelte-ignore state_referenced_locally
	let seen = $state.raw(workload.data!);
	// svelte-ignore state_referenced_locally
	let typed = $state(seen.image);
	const image = $derived(typed.trim());
	let confirming = $state(false);
	let problem = $state('');
	let busy = $state(false);
	/** The change that was made: to undo it is to return to revision before. */
	let made = $state.raw<{ image: string; before: number; operation: Polled<Operation> }>();
	let undoing = $state(false);

	const result = $derived(made?.operation.data);
	const failed = $derived(result?.done && result.phase !== 'Succeeded');

	$effect(() => made?.operation.start());
	$effect(() => {
		if (result?.done) workload.load();
	});

	function review(event: SubmitEvent) {
		event.preventDefault();
		problem = '';
		confirming = true;
	}

	async function confirm() {
		problem = '';
		busy = true;
		try {
			const { operation } = await setImage(seen.box, seen.name, image, seen.revision);
			made = { image, before: seen.revision, operation: follow(seen.box, operation) };
			workload.load();
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
			if (err instanceof ApiError && err.code === 'box_changed') {
				await workload.load();
				if (workload.data) seen = workload.data;
			} else if (err instanceof ApiError && err.code === 'invalid') confirming = false;
		} finally {
			busy = false;
		}
	}
</script>

{#snippet both(to: string)}
	<dl class="flex flex-col gap-2 [&_dd]:font-mono [&_dd]:wrap-anywhere [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400">
		<div><dt>Old image</dt><dd>{seen.image}</dd></div>
		<div><dt>New image</dt><dd>{to}</dd></div>
	</dl>
{/snippet}

{#if undoing && made}
	<p class="mb-4 text-sm">Return the Box to revision {made.before}, from before this change?</p>
	<RollbackForm box={seen.box} to={made.before} onchange={() => workload.load()} {onclose} />
{:else if made}
	<div class="flex flex-col gap-4 text-sm">
		<div role="status">
			{#if !result?.done}
				<p class="wrap-anywhere">Changing to {made.image}… You can close this: the change goes on.</p>
			{:else if failed}
				<p class="wrap-anywhere text-red-700 dark:text-red-400">
					The change to {made.image} {result.phase === 'Aborted' ? 'was aborted' : 'failed'}{result.reason ? `: ${result.reason}` : '.'}
				</p>
			{:else}
				<p class="wrap-anywhere">Changed to {made.image}.</p>
			{/if}
		</div>
		{#if made.operation.problem && !result?.done}
			<p role="alert" class="text-red-700 dark:text-red-400">{made.operation.problem}</p>
		{/if}
		{#if failed}
			<p>The Box still asks for the new image, so a later change of the Box tries it again. A rollback ends that.</p>
		{:else if result?.done}
			<div>
				<p>The next apply from Git can replace this. To keep it, set in the manifest of Workload {seen.name}:</p>
				<pre class="mt-2 overflow-x-auto rounded-md bg-stone-100 px-3 py-2 select-all dark:bg-stone-800">spec:
  image: {made.image}</pre>
			</div>
		{/if}
		<div class="flex justify-end gap-3">
			{#if failed}<Button.Root onclick={() => (undoing = true)} class={button}>Roll back…</Button.Root>{/if}
			<Button.Root onclick={onclose} class={button}>Close</Button.Root>
		</div>
	</div>
{:else if confirming}
	<div class="flex flex-col gap-4 text-sm">
		{@render both(image)}
		<p class="text-stone-500 dark:text-stone-400">
			This replaces the instances step by step, from revision {seen.revision} of the Box. An instance with a volume stops first, so it is down for a moment.
		</p>
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root onclick={() => { confirming = false; problem = ''; }} disabled={busy} class={button}>Back</Button.Root>
			<Button.Root onclick={confirm} disabled={busy || image === seen.image} class={button}>Change image</Button.Root>
		</div>
	</div>
{:else}
	<form onsubmit={review} class="flex flex-col gap-4 text-sm">
		<div>
			<Label.Root for="image" class="mb-1 block">Image</Label.Root>
			<input id="image" required maxlength="512" autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={typed} class="{field} font-mono" />
			<p class="mt-1 text-stone-500 dark:text-stone-400">
				With its registry, and a tag or a digest. A digest is always the same image; a tag can move to another.
			</p>
		</div>
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root type="button" onclick={onclose} class={button}>Cancel</Button.Root>
			<Button.Root type="submit" disabled={image === '' || image === seen.image} class={button}>Review</Button.Root>
		</div>
	</form>
{/if}
