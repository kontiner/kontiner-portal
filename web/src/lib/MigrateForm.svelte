<script lang="ts">
	import { Button } from 'bits-ui';
	import { getMigrationPlan, migrateInstance } from '#lib/api.ts';
	import { limitedVolumes } from '#lib/migrate.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { button, field } from '#lib/styles.ts';
	import { formatVolume } from '#lib/units.ts';

	interface Props {
		box: string;
		instance: string;
		onstarted: (operation: string) => void;
		onclose: () => void;
	}
	let { box, instance, onstarted, onclose }: Props = $props();

	const plan = new Polled((signal) => getMigrationPlan(box, instance, signal));
	$effect(() => plan.start());
	const p = $derived(plan.data);
	const able = $derived(p?.targets.filter((t) => !t.reason) ?? []);
	const unable = $derived(p?.targets.filter((t) => t.reason) ?? []);
	const limited = $derived(p ? limitedVolumes(p) : []);

	let node = $state('');
	// A node that can no longer take it is not chosen any more.
	const chosen = $derived(able.some((t) => t.node === node) ? node : '');
	let problem = $state('');
	let busy = $state(false);

	async function confirm(event: SubmitEvent) {
		event.preventDefault();
		problem = '';
		busy = true;
		try {
			onstarted((await migrateInstance(box, instance, chosen)).operation);
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
			plan.load();
		} finally {
			busy = false;
		}
	}
</script>

<form onsubmit={confirm} class="flex flex-col gap-4 text-sm">
	{#if plan.problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{plan.problem}</p>{/if}
	{#if p}
		<p class="break-all">{instance} runs on {p.node}.</p>
		{#if p.blocked}
			<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">It cannot be migrated now: {p.blocked}.</p>
		{:else}
			<label class="flex flex-col gap-1">
				To node
				<select bind:value={node} required class={field}>
					<option value="" disabled>{able.length ? 'Choose a node' : 'No node can take it'}</option>
					{#each able as t (t.node)}<option value={t.node}>{t.node}</option>{/each}
				</select>
			</label>
			{#if unable.length}
				<details open={!able.length}>
					<summary class="cursor-pointer text-stone-500 dark:text-stone-400">Nodes that cannot take it ({unable.length})</summary>
					<ul class="mt-1 list-disc pl-5 text-stone-500 dark:text-stone-400">
						{#each unable as t (t.node)}<li class="wrap-anywhere">{t.node}: {t.reason}</li>{/each}
					</ul>
				</details>
			{/if}
			{#if p.volumes.length}
				<div>
					<p>These volumes go along:</p>
					<ul class="mt-1 list-disc pl-5">
						{#each p.volumes as v (v.name)}
							{const size = $derived(formatVolume({ ...v, unlimited: v.unlimited ?? false }))}
							<li class="wrap-anywhere">{v.name}: {v.usedBytes === undefined ? 'size unknown' : `${size.used} used`}, {size.limit}</li>
						{/each}
					</ul>
				</div>
			{/if}
			{#if p.downtime}
				<p role="note" class="rounded-md border border-amber-400 p-3">
					<strong>There is downtime.</strong> The instance stops first, and the new one starts only when all of its volumes are copied and checked. That
					depends on their size and on the network.{#if box === 'portal'}
						This portal is down meanwhile.{/if}
				</p>
			{:else}
				<p>The new instance is ready before this one stops.</p>
			{/if}
			{#if limited.length}
				<p role="note" class="rounded-md border border-amber-400 p-3 wrap-anywhere">
					<strong>Limits stay behind.</strong> Set the limit of {limited.join(', ')} again on the new node. Until then, the volume can fill its disk.
				</p>
			{/if}
			<p class="text-stone-500 dark:text-stone-400">
				The Box cannot be changed until this ends. If it fails, the instance runs on {p.node} again{p.volumes.length ? ', with its volumes as they were' : ''}.
			</p>
		{/if}
	{:else if !plan.problem}
		<p class="text-stone-500 dark:text-stone-400">Loading…</p>
	{/if}
	{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
	<div class="flex justify-end gap-3">
		<Button.Root type="button" onclick={onclose} class={button}>Cancel</Button.Root>
		<Button.Root type="submit" disabled={busy || !chosen || !!p?.blocked} class={button}>Migrate</Button.Root>
	</div>
</form>
