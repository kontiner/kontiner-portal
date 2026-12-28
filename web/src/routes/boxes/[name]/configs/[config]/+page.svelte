<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import ConfigForm from '#lib/ConfigForm.svelte';
	import Dialog from '#lib/Dialog.svelte';
	import HiddenValues from '#lib/HiddenValues.svelte';
	import Problem from '#lib/Problem.svelte';
	import { ApiError, deleteConfig, getConfigs, revealKey, type Config } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { mayChange, mayReveal, session } from '#lib/session.svelte.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';

	const box = $derived(page.params.name ?? '');
	const name = $derived(page.params.config ?? '');
	const configs = $derived.by(() => {
		const of = box;
		return new Polled((signal) => getConfigs(of, signal), 10_000);
	});
	$effect(() => configs.start());
	const c = $derived(configs.data?.find((x) => x.name === name));

	let editing = $state(false);
	let opened = $state(0);
	/** What the user decides to delete. */
	let deleting = $state.raw<Config>();
	let problem = $state('');
	let busy = $state(false);
	$effect(() => {
		void [box, name]; // another Config starts afresh
		editing = false;
		deleting = undefined;
	});

	async function reveal(key: string) {
		const { value, version } = await revealKey(box, name, key);
		if (version !== c?.version) configs.load();
		return { value, at: version };
	}

	async function remove() {
		if (!deleting) return;
		problem = '';
		busy = true;
		try {
			await deleteConfig(box, name, deleting.version);
			await goto(`/boxes/${box}`);
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
			if (err instanceof ApiError && (err.code === 'config_changed' || err.code === 'in_use')) {
				await configs.load();
				// The user decides again on what it is now.
				if (c && !c.workloads.length) deleting = c;
			}
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{name} · {box} · Kontiner Portal</title></svelte:head>

<a href="/boxes/{box}" class="text-sm break-all text-stone-500 hover:underline dark:text-stone-400">Box {box}</a>
<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold break-all">Config {name}</h1>
	<Button.Root onclick={() => configs.load()} class={[button, 'ml-auto']}>Refresh</Button.Root>
</div>

<Problem problem={configs.problem} loadedAt={configs.data && configs.loadedAt} />

{#if c}
	<dl class="mb-6 flex flex-wrap gap-x-10 gap-y-3 text-sm [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400">
		<div><dt>Used by</dt><dd class="break-all">{#each c.workloads as w, i (w)}{i ? ', ' : ''}<a href="/boxes/{box}/workloads/{w}" class="hover:underline">{w}</a>{:else}No workload{/each}</dd></div>
		<div><dt>Updated</dt><dd>{formatDateTime(c.updatedAt)}, {formatAgo(c.updatedAt, configs.now)}</dd></div>
	</dl>
	<HiddenValues
		title="Keys"
		empty="This Config has no keys."
		names={c.keys}
		of="{box}/{name}"
		at={c.version}
		reveal={mayReveal(session.user, box) ? reveal : undefined}
	/>
	{#if mayReveal(session.user, box)}
		<p class="mt-2 text-xs text-stone-500 dark:text-stone-400">The activity log records who shows a value, not the value.</p>
	{/if}
	{#if c.synced}
		<p class="mt-3 text-sm">This Config is synced from Vault. Change it there.</p>
	{:else if mayChange(session.user, box)}
		{#if !c.version}
			<p class="mt-3 text-sm">This version of Kontiner cannot notice when two people change a Config at the same time, so it cannot be changed here. Upgrade Kontiner first.</p>
		{:else}
			<div class="mt-3 flex flex-wrap items-center gap-3">
				<Button.Root onclick={() => { opened++; editing = true; }} class={button}>Change Config</Button.Root>
				<Button.Root onclick={() => { problem = ''; deleting = c; }} disabled={c.workloads.length > 0} class={button}>Delete Config</Button.Root>
				{#if c.workloads.length}<span class="text-sm text-stone-500 dark:text-stone-400">To delete it, first remove it from the manifest.</span>{/if}
			</div>
		{/if}
	{/if}
{:else if configs.data}
	<p class="text-sm">This Box has no Config {name}.</p>
{:else if !configs.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}

<!-- Outside the block above: the form stays when someone deletes the Config meanwhile. -->
<Dialog bind:open={editing} title="Change Config {name}">
	{#key opened}
		<ConfigForm {box} config={c} onchange={() => configs.load()} onclose={() => (editing = false)} />
	{/key}
</Dialog>
<Dialog bind:open={() => deleting !== undefined, (open) => { if (!open) deleting = undefined; }} title="Delete Config {name}">
	{#if deleting}
		<div class="flex flex-col gap-4 text-sm">
			<p class="wrap-anywhere">Delete Config {name} of Box {box}, with {deleting.keys.length === 1 ? 'its key' : `its ${deleting.keys.length} keys`} {deleting.keys.join(', ')}?</p>
			<p>No workload uses it. Its values cannot be brought back.</p>
			{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
			<div class="flex justify-end gap-3">
				<Button.Root onclick={() => (deleting = undefined)} class={button}>Cancel</Button.Root>
				<Button.Root onclick={remove} disabled={busy} class={button}>Delete</Button.Root>
			</div>
		</div>
	{/if}
</Dialog>
