<script lang="ts">
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import CordonForm from '#lib/CordonForm.svelte';
	import Dialog from '#lib/Dialog.svelte';
	import NodeInstances from '#lib/NodeInstances.svelte';
	import NodeUsageCell from '#lib/NodeUsageCell.svelte';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import UsageHistory from '#lib/UsageHistory.svelte';
	import { ApiError, listNodes } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { load, seesNodes, session } from '#lib/session.svelte.ts';
	import { nodeStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo } from '#lib/time.ts';
	import { formatBytes } from '#lib/units.ts';

	const name = $derived(page.params.node ?? '');
	const allowed = $derived(!!session.user && seesNodes(session.user));

	const nodes = new Polled(async (signal) => {
		try {
			return await listNodes(signal);
		} catch (err) {
			// The user was limited meanwhile: the menu must change too.
			if (err instanceof ApiError && err.code === 'forbidden') await load();
			throw err;
		}
	});
	$effect(() => {
		if (allowed) return nodes.start();
	});
	const n = $derived(nodes.data?.find((n) => n.name === name));

	let instances = $state<ReturnType<typeof NodeInstances>>();
	let changing = $state(false);
	let uncordon = $state(false); // else cordon
	let opened = $state(0); // a new form each time
	const change = (to: boolean) => {
		uncordon = to;
		opened++;
		changing = true;
	};
	$effect(() => {
		void name;
		changing = false;
	});
</script>

<svelte:head><title>{name} · Kontiner Portal</title></svelte:head>

{#if !allowed}
	<p class="text-sm">Only users who may see every Box can see the nodes.</p>
{:else}
	<nav aria-label="Breadcrumb" class="text-sm text-stone-500 dark:text-stone-400">
		<a href="/nodes" class="hover:underline">Nodes</a>
	</nav>
	<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
		<h1 class="text-xl font-semibold break-all">{name}</h1>
		<div class="ml-auto flex flex-wrap gap-3">
			{#if n && session.user?.role === 'admin'}
				{#if n.cordoned || n.draining}<Button.Root onclick={() => change(true)} class={button}>Uncordon</Button.Root>
				{:else}<Button.Root onclick={() => change(false)} class={button}>Cordon</Button.Root>{/if}
				<Button.Root href="/nodes/{name}/drain" class={button}>{n.draining ? 'Drain progress' : 'Drain'}</Button.Root>
			{/if}
			<Button.Root onclick={() => {
					nodes.load();
					instances?.refresh();
				}} class={button}>Refresh</Button.Root>
		</div>
	</div>
	<Dialog bind:open={changing} title="{uncordon ? 'Uncordon' : 'Cordon'} {name}">
		{#key opened}<CordonForm {name} {uncordon} {nodes} onclose={() => (changing = false)} />{/key}
	</Dialog>
	<Problem problem={nodes.problem} loadedAt={nodes.data && nodes.loadedAt} />
	{#if n}
		<dl
			class="mb-6 flex flex-wrap gap-x-10 gap-y-3 text-sm [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400 [&_small]:block [&_small]:text-xs [&_small]:text-stone-500 dark:[&_small]:text-stone-400"
		>
			<div><dt>Status</dt><dd><StatusDot status={nodeStatus(n)} /></dd></div>
			<div><dt>Last report</dt><dd>{n.lastHeartbeat ? formatAgo(n.lastHeartbeat, nodes.now) : 'never'}</dd></div>
			<div><dt>CPU cores</dt><dd><NodeUsageCell usage={n.cpu} kind="cpu" /></dd></div>
			<div><dt>RAM</dt><dd><NodeUsageCell usage={n.memory} kind="memory" /></dd></div>
			<div>
				<dt>Disk</dt>
				<dd>
					{n.disk.used === undefined ? 'Unknown' : `${formatBytes(n.disk.used)} used`}
					{#if n.disk.free !== undefined}<small>{formatBytes(n.disk.free)} free</small>{/if}
				</dd>
			</div>
			<div><dt>Version</dt><dd>{n.agentVersion}<small>{n.arch}</small></dd></div>
		</dl>
		<UsageHistory of={{ node: name }} what=" of the whole host" />
		{#key name}<NodeInstances bind:this={instances} node={name} />{/key}
	{:else if nodes.data}
		<p class="text-sm">There is no such node.</p>
	{:else if !nodes.problem}
		<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
	{/if}
{/if}
