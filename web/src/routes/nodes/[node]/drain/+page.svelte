<script lang="ts">
	import { page } from '$app/state';
	import { Button, Label } from 'bits-ui';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import Table from '#lib/Table.svelte';
	import { ApiError, drainNode, getDrain, previewDrain, type DrainPreview, type DrainStatus, type Operation } from '#lib/api.ts';
	import { drainOutcome, drainSummary, readyPath } from '#lib/drain.ts';
	import { follow } from '#lib/operation.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { button, field } from '#lib/styles.ts';
	import { formatBytes, formatCores } from '#lib/units.ts';

	const name = $derived(page.params.node ?? '');
	const allowed = $derived(session.user?.role === 'admin');

	/** What the user decides on: it changes only when they ask, or are told. */
	let seen = $state.raw<DrainPreview>();
	let password = $state('');
	let problem = $state('');
	let busy = $state(false);
	let left = $state.raw<Polled<DrainStatus>>();
	let made = $state.raw<{ box: string; result: Polled<Operation> }[]>([]);

	const message = (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.');

	async function look() {
		const node = name;
		seen = undefined;
		const p = await previewDrain(node);
		if (node !== name) return;
		if (p.draining) watch();
		else seen = p;
	}
	function check() {
		problem = '';
		look().catch((err) => (problem = message(err)));
	}
	const watch = () => {
		const node = name;
		left = new Polled((signal) => getDrain(node, signal), 2000);
	};
	$effect(() => {
		void name;
		left = undefined;
		made = [];
		password = '';
		if (allowed) check();
	});
	$effect(() => left?.start());
	$effect(() => {
		const stops = made.map((m) => m.result.start());
		return () => stops.forEach((stop) => stop());
	});

	const moving = $derived(left?.data?.remaining.filter((r) => !r.blocked) ?? []);
	const blocked = $derived(left?.data?.remaining.filter((r) => r.blocked) ?? []);
	const failed = $derived(made.filter((m) => m.result.data?.done && m.result.data.phase !== 'Succeeded'));
	const sum = $derived(drainSummary(seen ?? { node: '', workloads: [] }));
	const stuck = (box: string) => left?.data?.stopped.includes(box) ?? false;
	const ended = $derived(moving.length > 0 && moving.every((r) => stuck(r.box)));

	async function confirm(event: SubmitEvent) {
		event.preventDefault();
		if (!seen || busy) return;
		problem = '';
		busy = true;
		const given = password;
		password = ''; // asked for each time
		try {
			const { operations } = await drainNode(name, seen.version, given);
			made = operations.filter((o) => o.box).map((o) => ({ box: o.box, result: follow(o.box, o.operation) }));
			watch();
		} catch (err) {
			problem = message(err);
			if (err instanceof ApiError && ['drain_changed', 'boxes_busy', 'result_unknown', 'drain_partial'].includes(err.code))
				await look().catch((err) => (problem = message(err)));
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Drain {name} · Kontiner Portal</title></svelte:head>

{#if !allowed}
	<p class="text-sm">Only an admin can drain a node.</p>
{:else}
	<nav aria-label="Breadcrumb" class="text-sm wrap-anywhere text-stone-500 dark:text-stone-400">
		<a href="/nodes" class="hover:underline">Nodes</a> / <a href="/nodes/{name}" class="hover:underline">{name}</a>
	</nav>
	<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
		<h1 class="text-xl font-semibold break-all">Drain {name}</h1>
		{#if !left}<div class="ml-auto"><Button.Root onclick={check} disabled={busy} class={button}>Check again</Button.Root></div>{/if}
	</div>
	<Problem {problem} />

	{#if left}
		<Problem problem={left.problem} loadedAt={left.data && left.loadedAt} />
		{#if left.data}
			<div role="status" class="mb-6 flex max-w-2xl flex-col gap-2 text-sm">
				{#if !left.data.draining}
					<p>This node is not draining any more: it was uncordoned. What had not moved stays on it.</p>
				{:else if left.data.done}
					<p>
						Drained.
						{#if blocked.length}{blocked.length} {blocked.length === 1 ? 'instance stays' : 'instances stay'} on the node.{:else}No instance is left on the node.{/if}
					</p>
				{:else if ended}
					<p class="text-red-700 dark:text-red-400">
						The drain has stopped before the end. {moving.length} {moving.length === 1 ? 'instance' : 'instances'} did not move and may still run here.
						Make room on the other nodes and apply the Box again, or uncordon this node.
					</p>
				{:else}
					<p>Draining: {moving.length} {moving.length === 1 ? 'instance' : 'instances'} still to move. You can leave this page: the drain goes on.</p>
				{/if}
				{#each failed as f (f.box)}
					<p class="wrap-anywhere text-red-700 dark:text-red-400">Box {f.box}: {f.result.data?.reason || 'the change did not succeed'}</p>
				{/each}
				<p>The node takes no new instances until you <a href="/nodes/{name}" class="underline">uncordon it</a>.</p>
			</div>
			<Table title="Left on this node" empty="Nothing." columns={['Instance', 'Workload', 'State']} items={left.data.remaining.map((r) => ({ ...r, id: r.instance }))}>
				{#snippet row(r)}
					<th scope="row" class="break-all">{r.instance}</th>
					<td class="break-all">{r.box}/{r.workload}</td>
					<td class="wrap-anywhere">{r.blocked ? `Stays: ${r.blocked}` : stuck(r.box) ? 'Did not move' : 'Moving'}</td>
				{/snippet}
			</Table>
		{:else if !left.problem}
			<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
		{/if}
	{:else if seen}
		<div class="mb-6 flex max-w-2xl flex-col gap-2 text-sm">
			<p>{sum.text}</p>
			{#if sum.downtime.length}
				<p class="font-medium text-red-700 dark:text-red-400">Downtime: {sum.downtime.join(', ')} will have no ready instance for a while{sum.lost.length ? ', or until there is room' : ''}.</p>
			{/if}
			{#each seen.warnings ?? [] as warning (warning)}<p class="wrap-anywhere text-amber-800 dark:text-amber-300">Note: {warning}.</p>{/each}
			{#if seen.busy?.length}<p class="wrap-anywhere text-amber-800 dark:text-amber-300">Changing now: {seen.busy.join(', ')}. Check again when that has ended.</p>{/if}
			<p class="text-stone-500 dark:text-stone-400">This is what Kontiner expects now, if every new instance becomes ready. Nothing has changed yet.</p>
		</div>
		<Table
			title="Workloads"
			empty="No instance runs on this node."
			columns={['Workload', 'Instances', 'Ready', 'Expected on']}
			items={seen.workloads.map((w) => ({ ...w, id: `${w.cronJob ? "CronJob" : "Workload"}/${w.box}/${w.workload}` }))}
		>
			{#snippet row(w)}
				<th scope="row" class="min-w-24 wrap-anywhere">{w.box}/{w.workload}{#if w.cronJob}<small>CronJob</small>{/if}</th>
				<td>
					<ul class="flex flex-col gap-1">
						{#each w.instances as i (i.id)}
							<li class="wrap-anywhere">
								<StatusDot status={drainOutcome(i)} /><span class="ml-2 text-xs text-stone-500 dark:text-stone-400">{i.id}{i.node === name ? '' : ` on ${i.node}`}</span>
								{#if i.reason}<small>{i.reason}</small>{/if}
							</li>
						{/each}
					</ul>
				</td>
				<td class="whitespace-nowrap tabular-nums">{#if !w.cronJob}{readyPath(w)}{#if w.downtime}<small class="text-red-700 dark:text-red-400">Downtime</small>{/if}{/if}</td>
				<td class="break-all">{[...new Set(w.targets ?? [])].join(', ')}</td>
			{/snippet}
		</Table>
		<Table
			title="Other nodes"
			empty="There are no other nodes."
			columns={['Name', 'Reserved CPU cores', 'Reserved RAM', 'New instances']}
			numeric={['Reserved CPU cores', 'Reserved RAM']}
			items={seen.nodes}
		>
			{#snippet row(n)}
				<th scope="row" class="break-all">{n.name}</th>
				<td class="text-right tabular-nums">{formatCores(n.allocated.cpuMillis)} → {formatCores(n.allocatedAfter.cpuMillis)}<small>of {formatCores(n.allocatable.cpuMillis)}</small></td>
				<td class="text-right tabular-nums">{formatBytes(n.allocated.memBytes)} → {formatBytes(n.allocatedAfter.memBytes)}<small>of {formatBytes(n.allocatable.memBytes)}</small></td>
				<td class="wrap-anywhere">{n.unavailable ? `No: ${n.unavailable}` : 'Yes'}</td>
			{/snippet}
		</Table>
		<form onsubmit={confirm} class="mt-6 flex max-w-md flex-col gap-3 text-sm">
			<p>The node also takes no new instances until it is uncordoned. If the outcome changes before you confirm, nothing happens.</p>
			<div>
				<Label.Root for="drain-password" class="font-medium">Your password</Label.Root>
				<input id="drain-password" type="password" required autocomplete="current-password" bind:value={password} class="{field} mt-1" />
			</div>
			<div class="flex justify-end gap-3">
				<Button.Root href="/nodes/{name}" class={button}>Cancel</Button.Root>
				<Button.Root type="submit" disabled={busy || !password || !!seen.busy?.length} class={button}>Drain node</Button.Root>
			</div>
		</form>
	{:else if !problem}
		<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
	{/if}
{/if}
