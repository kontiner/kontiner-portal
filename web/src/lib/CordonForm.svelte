<script lang="ts">
	import { Button } from 'bits-ui';
	import { ApiError, cordonNode, uncordonNode, type Node } from '#lib/api.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import { button } from '#lib/styles.ts';

	let { name, uncordon, nodes, onclose }: { name: string; uncordon: boolean; nodes: Polled<Node[]>; onclose: () => void } = $props();

	const node = () => nodes.data?.find((n) => n.name === name);
	// What the user decides on: it changes only when they are told.
	let draining = $state(node()?.draining ?? false);
	let problem = $state('');
	let busy = $state(false);

	async function confirm() {
		problem = '';
		busy = true;
		try {
			await (uncordon ? uncordonNode(name, draining) : cordonNode(name));
			nodes.load();
			onclose();
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
			await nodes.load();
			if (err instanceof ApiError && err.code === 'node_draining') draining = true;
		} finally {
			busy = false;
		}
	}
</script>

<div class="flex flex-col gap-4 text-sm">
	{#if uncordon}
		<p>New instances may start on this node again. Nothing moves back to it by itself.</p>
		{#if draining}<p>This node is draining. Uncordon ends that: instances that have not moved yet stay here.</p>{/if}
	{:else}
		<p>No new instance starts on this node until it is uncordoned. The instances that run on it keep running.</p>
		<p>If the other nodes have no room, a new instance or a replacement cannot start.</p>
	{/if}
	{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
	<div class="flex justify-end gap-3">
		<Button.Root onclick={onclose} class={button}>Cancel</Button.Root>
		<Button.Root onclick={confirm} disabled={busy} class={button}>{uncordon ? 'Uncordon' : 'Cordon'}</Button.Root>
	</div>
</div>
