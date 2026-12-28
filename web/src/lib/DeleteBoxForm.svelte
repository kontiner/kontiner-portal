<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { ApiError, canDeleteBox, deleteBox, getBox, getConfigs, type BoxDetail, type Operation } from '#lib/api.ts';
	import { follow } from '#lib/operation.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import { button, field } from '#lib/styles.ts';

	let { name, onchange, onclose }: { name: string; onchange: () => void; onclose: () => void } = $props();

	/** The Box that the user decides on. */
	let seen = $state.raw<BoxDetail>();
	let configs = $state.raw<string[]>([]);
	let supported = $state(true);
	let typed = $state('');
	let password = $state('');
	let problem = $state('');
	let busy = $state(false);
	let made = $state.raw<Polled<Operation>>();

	const result = $derived(made?.data);
	const failed = $derived(result?.done && result.phase !== 'Succeeded');
	const message = (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.');
	const names = (items: { name: string }[]) => items.map((i) => i.name).join(', ');

	$effect(() => made?.start());
	$effect(() => {
		if (result?.done) onchange();
	});

	async function look() {
		seen = undefined;
		const [box, known, can] = await Promise.all([getBox(name), getConfigs(name).catch(() => []), canDeleteBox(name)]);
		supported = can;
		configs = known.map((c) => c.name);
		seen = box;
	}
	$effect(() => {
		look().catch((err) => (problem = message(err)));
	});

	async function confirm(event: SubmitEvent) {
		event.preventDefault();
		if (!seen || busy) return;
		problem = '';
		busy = true;
		const given = password;
		password = ''; // asked for each time
		try {
			made = follow(name, (await deleteBox(name, typed, given, seen.revision)).operation);
			onchange();
		} catch (err) {
			problem = message(err);
			if (err instanceof ApiError && err.code === 'box_changed') {
				typed = '';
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
				<p>Deleting it: its instances stop… You can close this: the delete goes on.</p>
			{:else if failed}
				<p class="wrap-anywhere text-red-700 dark:text-red-400">The delete failed{result.reason ? `: ${result.reason}` : '.'}</p>
			{:else}
				<p>Deleted. Its volumes are kept.</p>
			{/if}
		</div>
		{#if made.problem && !result?.done}<p role="alert" class="text-red-700 dark:text-red-400">{made.problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root href="/" class={button}>All Boxes</Button.Root>
			<Button.Root onclick={onclose} class={button}>Close</Button.Root>
		</div>
	{:else if !supported}
		<p>This version of Kontiner cannot make sure that it deletes only the Box that you see here, so the portal does not delete it. Upgrade Kontiner first, or use <code>kt delete box {name}</code>.</p>
		<div class="flex justify-end"><Button.Root onclick={onclose} class={button}>Close</Button.Root></div>
	{:else}
		{#if seen}
			<div>
				<h3 class="mb-1 font-medium">This stops and removes</h3>
				<ul class="flex max-h-60 list-disc flex-col gap-1 overflow-y-auto pl-5 wrap-anywhere">
					{#if seen.workloads.length}<li>Workloads, with {seen.instances} {seen.instances === 1 ? 'instance' : 'instances'}: {names(seen.workloads)}</li>{/if}
					{#if seen.cronJobs.length}<li>CronJobs: {names(seen.cronJobs)}</li>{/if}
					{#if seen.services.length}<li>Services, also for other Boxes that use them: {names(seen.services)}</li>{/if}
					{#each seen.ingresses as i (i.name)}<li>The address {i.host}{i.path}, which stops answering</li>{/each}
				</ul>
			</div>
			<div>
				<h3 class="mb-1 font-medium">This stays</h3>
				<ul class="flex max-h-40 list-disc flex-col gap-1 overflow-y-auto pl-5 wrap-anywhere">
					<li>{#if seen.volumes.length}Volumes and their data: {names(seen.volumes)}{:else}No volumes: this Box has none{/if}</li>
					{#if configs.length}<li>Configs: {configs.join(', ')}</li>{/if}
					<li>Secrets, and the history of revisions</li>
				</ul>
			</div>
			<p>It cannot be aborted. To bring the Box back, apply its manifest again after the delete has ended.</p>
		{:else if !problem}
			<p class="text-stone-500 dark:text-stone-400">Loading…</p>
		{/if}
		<form onsubmit={confirm} class="flex flex-col gap-3">
			<div>
				<Label.Root for="delete-name" class="font-medium">Type the name of the Box: <code class="break-all">{name}</code></Label.Root>
				<input id="delete-name" required autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={typed} class="{field} mt-1" />
			</div>
			<div>
				<Label.Root for="delete-password" class="font-medium">Your password</Label.Root>
				<input id="delete-password" type="password" required autocomplete="current-password" bind:value={password} class="{field} mt-1" />
			</div>
			{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
			<div class="flex justify-end gap-3">
				<Button.Root type="button" onclick={onclose} class={button}>Cancel</Button.Root>
				<Button.Root type="submit" disabled={busy || !seen || typed !== name || !password} class={button}>Delete Box</Button.Root>
			</div>
		</form>
	{/if}
</div>
