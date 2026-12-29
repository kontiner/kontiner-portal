<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { createVolume, getVolume, type Node, type VolumeStatus } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { button, field } from '#lib/styles.ts';
	import { formatBytes } from '#lib/units.ts';
	import { namePattern, sizeUnits, unfit } from '#lib/volume.ts';

	let { nodes, onclose }: { nodes: Polled<Node[]>; onclose: () => void } = $props();

	let name = $state('');
	let size = $state<number | null>(null);
	let unit = $state<keyof typeof sizeUnits>('GiB');
	let node = $state('');
	let problem = $state('');
	let busy = $state(false);
	let made = $state.raw<{ name: string; node: string; volume: Polled<VolumeStatus> }>();

	const bytes = $derived(Math.ceil((size ?? 0) * sizeUnits[unit]));
	const chosen = $derived(nodes.data?.find((n) => n.name === node));
	// A node can become unfit after it was chosen.
	const why = $derived(chosen ? unfit(chosen, bytes) : '');
	const ready = $derived(made?.volume.data?.status === 'Ready');

	$effect(() => made?.volume.start());

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		problem = '';
		busy = true;
		const [n, on] = [name, node];
		try {
			await createVolume(n, on, bytes);
			made = { name: n, node: on, volume: new Polled((signal) => getVolume(n, signal), 2000) };
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
			nodes.load();
		} finally {
			busy = false;
		}
	}
</script>

{#if made}
	<div class="flex flex-col gap-4 text-sm">
		<div role="status">
			{#if ready}
				<p class="wrap-anywhere">Volume {made.name} is ready on {made.node}.</p>
			{:else}
				<p class="wrap-anywhere">{made.node} was asked to create volume {made.name}. This goes on if you close this.</p>
			{/if}
		</div>
		<p>To use it, declare it in a Box and mount it in a workload. Instances with this volume run on {made.node} only.</p>
		{#if made.volume.problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{made.volume.problem}</p>{/if}
		<div class="flex justify-end"><Button.Root onclick={onclose} class={button}>Close</Button.Root></div>
	</div>
{:else}
	<form onsubmit={submit} class="flex flex-col gap-4 text-sm">
		<div>
			<Label.Root for="volume-name" class="font-medium">Name</Label.Root>
			<input id="volume-name" required maxlength="63" pattern={namePattern} title="Lowercase letters, digits, and dashes, with no dash at either end" disabled={busy} autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={name} class="{field} mt-1" />
		</div>
		<div>
			<Label.Root for="volume-size" class="font-medium">Expected size</Label.Root>
			<div class="mt-1 flex gap-2">
				<input id="volume-size" type="number" required min="0.1" step="any" disabled={busy} aria-describedby="volume-size-note" bind:value={size} class={field} />
				<select aria-label="Unit" disabled={busy} bind:value={unit} class="{field} w-auto!">
					{#each Object.keys(sizeUnits) as u (u)}<option value={u}>{u}</option>{/each}
				</select>
			</div>
			<p id="volume-size-note" class="mt-1 text-stone-500 dark:text-stone-400">
				Only to check that the node has room now. Nothing is reserved, and the volume can grow until the disk is full.
			</p>
		</div>
		<div>
			<Label.Root for="volume-node" class="font-medium">Node</Label.Root>
			<select id="volume-node" required disabled={busy} bind:value={node} class="{field} mt-1">
				<option value="" disabled>Choose a node</option>
				{#each nodes.data ?? [] as n (n.name)}
					<option value={n.name} disabled={!!unfit(n, bytes)}>{n.name}: {unfit(n, bytes) || `${formatBytes(n.disk.free ?? 0)} free`}</option>
				{/each}
			</select>
			{#if why}<p class="mt-1 wrap-anywhere text-red-700 dark:text-red-400">{node} cannot be used: {why}.</p>{/if}
		</div>
		<p>The portal cannot move or delete a volume.</p>
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root type="button" onclick={onclose} class={button}>Cancel</Button.Root>
			<Button.Root type="submit" disabled={busy || !!why} class={button}>Create volume</Button.Root>
		</div>
	</form>
{/if}
