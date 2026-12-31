<script lang="ts">
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import CopyIP from '#lib/CopyIP.svelte';
	import DeleteInstanceForm from '#lib/DeleteInstanceForm.svelte';
	import Dialog from '#lib/Dialog.svelte';
	import EnvironmentTable from '#lib/EnvironmentTable.svelte';
	import ImageForm from '#lib/ImageForm.svelte';
	import LimitsForm from '#lib/LimitsForm.svelte';
	import Problem from '#lib/Problem.svelte';
	import RestartForm from '#lib/RestartForm.svelte';
	import ScaleForm from '#lib/ScaleForm.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import Table from '#lib/Table.svelte';
	import UsageCell from '#lib/UsageCell.svelte';
	import UsageHistory from '#lib/UsageHistory.svelte';
	import { getWorkload } from '#lib/api.ts';
	import { formatLimits } from '#lib/limits.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { mayChange, mayReveal, session } from '#lib/session.svelte.ts';
	import { formatScaling } from '#lib/scaling.ts';
	import { instanceStatus, workloadStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo } from '#lib/time.ts';
	import { formatBytes, formatUsedCores } from '#lib/units.ts';

	const box = $derived(page.params.name ?? '');
	const name = $derived(page.params.workload ?? '');
	// Another workload starts afresh, so one never shows another's data.
	const workload = $derived.by(() => {
		const [inBox, of] = [box, name];
		return new Polled((signal) => getWorkload(inBox, of, signal));
	});
	$effect(() => workload.start());

	const w = $derived(workload.data);
	let scaling = $state(false);
	let restarting = $state(false);
	let imaging = $state(false);
	let limiting = $state(false);
	let deleting = $state(false);
	let chosen = $state(''); // the instance to delete
	let opened = $state(0); // each time, the form starts afresh
	$effect(() => {
		void [box, name]; // another workload closes the form of this one
		scaling = restarting = imaging = limiting = deleting = false;
	});
	const changeable = $derived(!!w && !w.plugin && mayChange(session.user, box));
</script>

{#snippet unknown()}<span class="text-stone-500 dark:text-stone-400">Unknown</span>{/snippet}

<svelte:head><title>{name} · {box} · Kontiner Portal</title></svelte:head>

<nav aria-label="Breadcrumb" class="text-sm text-stone-500 dark:text-stone-400">
	<a href="/" class="hover:underline">Boxes</a> /
	<a href="/boxes/{box}" class="hover:underline">{box}</a>
</nav>
<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold break-all">{name}</h1>
	<div class="ml-auto flex flex-wrap gap-3">
		{#if w && changeable}
			<Button.Root onclick={() => { opened++; imaging = true; }} class={button}>Change image</Button.Root>
			<Button.Root onclick={() => { opened++; scaling = true; }} class={button}>Change replicas</Button.Root>
			<Button.Root onclick={() => { opened++; limiting = true; }} class={button}>Change limits</Button.Root>
			<Button.Root onclick={() => { opened++; restarting = true; }} disabled={w.replicas === 0} class={button}>Restart</Button.Root>
		{/if}
		<Button.Root onclick={() => workload.load()} class={button}>Refresh</Button.Root>
	</div>
</div>

<Problem problem={workload.problem} loadedAt={w && workload.loadedAt} />

{#if w}
	<dl class="mb-6 flex flex-wrap gap-x-10 gap-y-3 text-sm [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400">
		<div><dt>Status</dt><dd><StatusDot status={workloadStatus(w)} /></dd></div>
		<div><dt>Ready</dt><dd>{w.ready}/{w.replicas}</dd></div>
		<div><dt>CPU cores</dt><dd><UsageCell usage={w.cpu} kind="cpu" /></dd></div>
		<div><dt>RAM</dt><dd><UsageCell usage={w.memory} kind="memory" /></dd></div>
		{#if formatScaling(w)}<div><dt>Scaling</dt><dd>{formatScaling(w)}</dd></div>{/if}
		{#if w.advice}
			<div>
				<dt>Recommended for each replica</dt>
				<dd>
					{w.advice.change ? formatLimits(w.advice) : 'Keep the current requests and limits'}
					{#each w.advice.reasons as reason (reason)}<small class="block text-stone-500 dark:text-stone-400">{reason}</small>{/each}
				</dd>
			</div>
		{/if}
		<div><dt>Image</dt><dd class="break-all">{w.image}</dd></div>
		{#if w.plugin}<div><dt>Managed by</dt><dd>A plugin, so it is read only here</dd></div>{/if}
	</dl>

	<UsageHistory of={{ box, workload: name }} />

	<Table
		title="Instances"
		empty="This workload has no instances."
		columns={['ID', 'Status', 'Node', 'Internal IP', 'Revision', 'CPU cores', 'RAM', 'Last report', ...(changeable ? ['Action'] : [])]}
		numeric={['Revision', 'CPU cores', 'RAM']}
		items={w.items}
	>
		{#snippet row(i)}
			<th scope="row" class="break-all">
				<a href="/boxes/{box}/instances/{i.id}" class="hover:underline">{i.id}</a>
			</th>
			<td class="whitespace-nowrap"><StatusDot status={instanceStatus(i)} /></td>
			<td>{i.node}</td>
			<td class="whitespace-nowrap"><CopyIP ip={i.ip} /></td>
			<td class="text-right tabular-nums">
				{i.revision}{#if i.revision !== w.revision}<span class="text-stone-500 dark:text-stone-400">, old</span>{/if}
			</td>
			<td class="text-right tabular-nums">
				{#if i.cpuCores === undefined}{@render unknown()}{:else}{formatUsedCores(i.cpuCores)}{/if}
			</td>
			<td class="text-right whitespace-nowrap tabular-nums">
				{#if i.memoryBytes === undefined}{@render unknown()}{:else}{formatBytes(i.memoryBytes)}{/if}
			</td>
			<td class="break-words">
				{#if i.reportedAt}{formatAgo(i.reportedAt, workload.now)}{:else}{@render unknown()}{/if}
				{#if i.reason}<small>{i.reason}</small>{/if}
			</td>
			{#if changeable}
				<td>
					<Button.Root
						onclick={() => { opened++; chosen = i.id; deleting = true; }}
						disabled={i.stopping}
						aria-label="Delete {i.id}"
						class="hover:underline disabled:opacity-50 disabled:hover:no-underline">Delete</Button.Root
					>
				</td>
			{/if}
		{/snippet}
	</Table>

	<EnvironmentTable {box} {name} reveals={mayReveal(session.user, box)} {changeable} onchange={() => workload.load()} />
{:else if !workload.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}

{#if w}
	<Dialog bind:open={scaling} title="Change the replicas of {name}">
		{#key opened}<ScaleForm {workload} onclose={() => (scaling = false)} />{/key}
	</Dialog>
	<Dialog bind:open={imaging} title="Change the image of {name}">
		{#key opened}<ImageForm {workload} onclose={() => (imaging = false)} />{/key}
	</Dialog>
	<Dialog bind:open={limiting} title="Change the limits of {name}">
		{#key opened}<LimitsForm {box} {name} advice={w.advice} onchange={() => workload.load()} onclose={() => (limiting = false)} />{/key}
	</Dialog>
	<Dialog bind:open={deleting} title="Delete this instance?">
		{#key opened}<DeleteInstanceForm {box} workload={name} id={chosen} onchange={() => workload.load()} onclose={() => (deleting = false)} />{/key}
	</Dialog>
	<Dialog bind:open={restarting} title="Restart {name}?">
		{#key opened}<RestartForm {workload} onclose={() => (restarting = false)} />{/key}
	</Dialog>
{/if}
