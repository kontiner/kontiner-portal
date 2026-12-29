<script lang="ts">
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import BoxTabs from '#lib/BoxTabs.svelte';
	import ConfigForm from '#lib/ConfigForm.svelte';
	import DeleteBoxForm from '#lib/DeleteBoxForm.svelte';
	import Dialog from '#lib/Dialog.svelte';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import UsageHistory from '#lib/UsageHistory.svelte';
	import Table from '#lib/Table.svelte';
	import UsageCell from '#lib/UsageCell.svelte';
	import { getBox, getConfigs, getSecrets } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { mayChange, mayDelete, session } from '#lib/session.svelte.ts';
	import { boxStatus, eventStatus, lastRunStatus, volumeStatus, workloadStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';
	import { formatVolume } from '#lib/units.ts';

	const name = $derived(page.params.name ?? '');
	// Another name starts afresh, so one Box never shows another's data.
	const box = $derived.by(() => {
		const of = name;
		return new Polled((signal) => getBox(of, signal));
	});
	$effect(() => box.start());

	const secrets = $derived.by(() => {
		const of = name;
		return new Polled((signal) => getSecrets(of, signal), 30_000);
	});
	$effect(() => secrets.start());

	const configs = $derived.by(() => {
		const of = name;
		return new Polled((signal) => getConfigs(of, signal), 30_000);
	});
	$effect(() => configs.start());
	/** The master is too old to change a Config safely; without any Config the server finds out. */
	const readOnly = $derived(configs.data?.some((c) => c.version === '') ?? true);
	let adding = $state(false);
	let opened = $state(0);
	let deleting = $state(false);
	$effect(() => {
		void name;
		adding = deleting = false;
	});

	const b = $derived(box.data);
</script>

<svelte:head><title>{name} · Kontiner Portal</title></svelte:head>

<a href="/" class="text-sm text-stone-500 hover:underline dark:text-stone-400">Boxes</a>
<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold break-all">{name}</h1>
	<div class="ml-auto flex flex-wrap gap-3">
		{#if mayChange(session.user, name)}<Button.Root href="/apply?box={name}" class={button}>Apply manifest</Button.Root>{/if}
		{#if b && mayDelete(session.user, name)}<Button.Root onclick={() => { opened++; deleting = true; }} class={button}>Delete Box</Button.Root>{/if}
		<Button.Root onclick={() => box.load()} class={button}>Refresh</Button.Root>
	</div>
</div>

<!-- Outside of what shows the Box, because it also tells how the delete ends. -->
<Dialog bind:open={deleting} title="Delete the Box {name}">
	{#key opened}
		<DeleteBoxForm {name} onchange={() => box.load()} onclose={() => (deleting = false)} />
	{/key}
</Dialog>

<BoxTabs box={name} />

<Problem problem={box.problem} loadedAt={b && box.loadedAt} />

{#if b}
	<dl class="mb-6 flex flex-wrap gap-x-10 gap-y-3 text-sm [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400">
		<div><dt>Status</dt><dd><StatusDot status={boxStatus(b)} /></dd></div>
		<div><dt>Ready</dt><dd>{b.ready}/{b.instances}</dd></div>
		<div><dt>CPU cores of workloads</dt><dd><UsageCell usage={b.cpu} kind="cpu" /></dd></div>
		<div><dt>RAM of workloads</dt><dd><UsageCell usage={b.memory} kind="memory" /></dd></div>
		<div>
			<dt>Revision</dt>
			<dd>
				{b.revision}{#if b.lastSucceededRevision !== b.revision}, last good: {b.lastSucceededRevision || 'none'}{/if}
			</dd>
		</div>
		<div><dt>Updated</dt><dd>{formatDateTime(b.updatedAt)}, {formatAgo(b.updatedAt, box.now)}</dd></div>
	</dl>

	<UsageHistory of={{ box: name }} what=" of workloads" />

	<Table
		title="Workloads"
		empty="This Box has no workloads."
		columns={['Name', 'Status', 'Ready', 'CPU cores', 'RAM', 'Image']}
		numeric={['Ready', 'CPU cores', 'RAM']}
		items={b.workloads}
	>
		{#snippet row(w)}
			<th scope="row"><a href="/boxes/{name}/workloads/{w.name}" class="hover:underline">{w.name}</a></th>
			<td class="whitespace-nowrap"><StatusDot status={workloadStatus(w)} /></td>
			<td class="text-right tabular-nums">{w.ready}/{w.replicas}</td>
			<td class="text-right tabular-nums"><UsageCell usage={w.cpu} kind="cpu" /></td>
			<td class="text-right tabular-nums"><UsageCell usage={w.memory} kind="memory" /></td>
			<td class="break-all">{w.image}</td>
		{/snippet}
	</Table>

	<Table
		title="CronJobs"
		empty="This Box has no CronJobs."
		columns={['Name', 'Schedule', 'Last run', 'Next run']}
		items={b.cronJobs}
	>
		{#snippet row(j)}
			<th scope="row">{j.name}</th>
			<td class="whitespace-nowrap"><code>{j.schedule}</code><small>{j.timeZone}</small></td>
			<td>
				{#if j.last}
					<StatusDot status={lastRunStatus(j.last)} />
					<small>{formatDateTime(j.last.scheduled)}, {formatAgo(j.last.scheduled, box.now)}</small>
					{#if j.last.reason}<small>{j.last.reason}</small>{/if}
				{:else}
					No runs yet
				{/if}
			</td>
			<td>
				{#if j.suspend}Suspended{:else if j.next}{formatDateTime(j.next)}{:else}None planned{/if}
				{#if j.waiting}<small>Waiting: {j.waiting}</small>{/if}
			</td>
		{/snippet}
	</Table>

	<Table
		title="Services"
		empty="This Box has no Services."
		columns={['Name', 'Type', 'Port', 'Workload', 'Ready instances']}
		numeric={['Ready instances']}
		items={b.services}
	>
		{#snippet row(s)}
			<th scope="row">{s.name}</th>
			<td>{s.type}</td>
			<td class="whitespace-nowrap">
				{s.port}/{s.protocol}<small>to {s.targetPort} in the instance</small>
				{#if s.nodePort}<small>{s.nodePort} on every node</small>{/if}
			</td>
			<td>{s.workload}</td>
			<td class="text-right tabular-nums">{s.endpoints}</td>
		{/snippet}
	</Table>

	<Table
		title="Ingresses"
		empty="This Box has no Ingresses."
		columns={['Name', 'Host and path', 'Service', 'Ready instances']}
		numeric={['Ready instances']}
		items={b.ingresses}
	>
		{#snippet row(i)}
			<th scope="row">{i.name}</th>
			<td class="break-all">{i.host}{i.path}</td>
			<td>{i.service}</td>
			<td class="text-right tabular-nums">{i.backends}</td>
		{/snippet}
	</Table>

	<Table
		title="Volumes"
		empty="This Box has no volumes."
		columns={['Name', 'Status', 'Space used', 'Node', 'Used by']}
		numeric={['Space used']}
		items={b.volumes}
	>
		{#snippet row(v)}
			<th scope="row"><a href="/boxes/{name}/volumes/{v.name}" class="hover:underline">{v.name}</a></th>
			<td class="whitespace-nowrap"><StatusDot status={volumeStatus(v)} /></td>
			<td class="text-right whitespace-nowrap tabular-nums">{formatVolume(v).used}<small>{formatVolume(v).limit}</small></td>
			<td>{v.nodes.join(', ')}</td>
			<td class="break-all">{v.usedBy}</td>
		{/snippet}
	</Table>

	<!-- The whole list is new after each load, so nothing is there twice. -->
	<Table
		title="Recent events"
		empty="Nothing has happened to this Box recently."
		columns={['Time', 'Type', 'Message']}
		items={b.events.map((e, i) => ({ ...e, id: String(i) }))}
	>
		{#snippet row(e)}
			<td class="whitespace-nowrap">{formatDateTime(e.time)}<small>{formatAgo(e.time, box.now)}</small></td>
			<td class="whitespace-nowrap"><StatusDot status={eventStatus(e)} /></td>
			<td class="wrap-anywhere">{e.message}</td>
		{/snippet}
	</Table>

	{#if configs.data}
		<Table
			title="Configs"
			empty="This Box has no Configs."
			columns={['Name', 'Keys', 'Used by', 'Updated']}
			items={configs.data}
		>
			{#snippet row(c)}
				<th scope="row" class="break-all">
					<a href="/boxes/{name}/configs/{c.name}" class="hover:underline">{c.name}</a>{#if c.synced}<small>Synced from Vault</small>{/if}
				</th>
				<td class="break-all">{#each c.keys as key (key)}<code class="mr-3 inline-block">{key}</code>{/each}</td>
				<td class="break-all">{c.workloads.join(', ') || 'No workload'}</td>
				<td>{formatDateTime(c.updatedAt)}, {formatAgo(c.updatedAt, box.now)}</td>
			{/snippet}
		</Table>
		{#if mayChange(session.user, name) && !readOnly}
			<Button.Root onclick={() => { opened++; adding = true; }} class={[button, 'mt-3']}>New Config</Button.Root>
			<Dialog bind:open={adding} title="New Config in {name}">
				{#key opened}
					<ConfigForm box={name} onchange={() => configs.load()} onclose={() => (adding = false)} />
				{/key}
			</Dialog>
		{/if}
	{:else if configs.problem}
		<h2 class="mt-6 mb-2 font-semibold">Configs</h2>
		<Problem problem={configs.problem} />
	{/if}

	{#if secrets.data}
		<Table
			title="Secrets"
			empty="This Box has no Secrets."
			columns={['Name', 'Keys', 'Updated']}
			items={secrets.data}
		>
			{#snippet row(s)}
				<th scope="row" class="break-all">{s.name}{#if s.synced}<small>Synced from Vault</small>{/if}</th>
				<td class="break-all">{#each s.keys as key (key)}<code class="mr-3 inline-block">{key}</code>{:else}None{/each}</td>
				<td>{#if s.updatedAt}{formatDateTime(s.updatedAt)}, {formatAgo(s.updatedAt, box.now)}{:else}Unknown{/if}</td>
			{/snippet}
		</Table>
		<p class="mt-2 text-xs text-stone-500 dark:text-stone-400">The portal never sees the values. Change them with <code>kt secret set</code>.</p>
	{:else if secrets.problem}
		<h2 class="mt-6 mb-2 font-semibold">Secrets</h2>
		<Problem problem={secrets.problem} />
	{/if}
{:else if !box.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
