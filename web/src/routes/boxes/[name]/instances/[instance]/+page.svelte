<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import CommandForm from '#lib/CommandForm.svelte';
	import Terminal from '#lib/Terminal.svelte';
	import CopyIP from '#lib/CopyIP.svelte';
	import Dialog from '#lib/Dialog.svelte';
	import MigrateForm from '#lib/MigrateForm.svelte';
	import MigrationProgress from '#lib/MigrationProgress.svelte';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import UsageHistory from '#lib/UsageHistory.svelte';
	import { getInstance, getLogs } from '#lib/api.ts';
	import { follow } from '#lib/logs.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { mayMigrate, mayRun, session } from '#lib/session.svelte.ts';
	import { instanceStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatDateTime } from '#lib/time.ts';

	const box = $derived(page.params.name ?? '');
	const instance = $derived(page.params.instance ?? '');
	// Another instance starts afresh, so one never shows another's lines.
	const logs = $derived.by(() => {
		const [inBox, of] = [box, instance];
		return new Polled(
			follow((cursor, signal) => getLogs(inBox, of, cursor, signal)),
			2000
		);
	});
	$effect(() => logs.start());

	const detail = $derived.by(() => {
		const [inBox, of] = [box, instance];
		return new Polled((signal) => getInstance(inBox, of, signal));
	});
	$effect(() => detail.start()); // the logs say what is wrong when it fails
	const i = $derived(detail.data);

	let migrate = $state(false);
	/** In the address, so that it is still followed after a reload. */
	const migration = $derived(page.url.searchParams.get('migration') ?? '');

	let view = $state<HTMLElement>();
	/** Keeps the newest line in view until the reader scrolls up. */
	let atEnd = $state(true);
	$effect(() => {
		if (logs.data && view && atEnd) view.scrollTop = view.scrollHeight;
	});

	const colors: Record<string, string> = {
		stderr: 'text-red-700 dark:text-red-400',
		event: 'text-teal-700 dark:text-teal-400'
	};
</script>

<svelte:head><title>{instance} · {box} · Kontiner Portal</title></svelte:head>

<nav aria-label="Breadcrumb" class="text-sm text-stone-500 dark:text-stone-400">
	<a href="/" class="hover:underline">Boxes</a> /
	<a href="/boxes/{box}" class="hover:underline">{box}</a>
</nav>
<h1 class="mt-1 mb-4 text-xl font-semibold break-all">{instance}</h1>

{#if i}
	<dl class="mb-6 flex flex-wrap gap-x-10 gap-y-3 text-sm [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400">
		<div><dt>Status</dt><dd><StatusDot status={instanceStatus(i)} /></dd></div>
		{#if i.workload}
			<div><dt>Workload</dt><dd><a href="/boxes/{box}/workloads/{i.workload}" class="hover:underline">{i.workload}</a></dd></div>
		{:else if i.cronJob}
			<div><dt>CronJob</dt><dd>{i.cronJob}</dd></div>
		{/if}
		<div><dt>Node</dt><dd>{i.node}</dd></div>
		<div>
			<dt>Internal IP</dt>
			<dd>
				<CopyIP ip={i.ip} />
				<small class="block text-xs text-stone-500 dark:text-stone-400">Only for instances of this Box, unless a Service is shared. A new instance gets another.</small>
			</dd>
		</div>
	</dl>
{/if}

{#if migration && mayMigrate(session.user, box)}
	{#key migration}<MigrationProgress {box} operation={migration} onchange={() => detail.load()} />{/key}
{:else if i?.workload && !i.plugin && !i.stopping && mayMigrate(session.user, box)}
	<Button.Root onclick={() => (migrate = true)} class={button}>Migrate</Button.Root>
	<Dialog bind:open={migrate} title="Migrate instance">
		<MigrateForm
			{box}
			{instance}
			onclose={() => (migrate = false)}
			onstarted={(operation) => {
				migrate = false;
				goto(`?migration=${encodeURIComponent(operation)}`, { replace: true, reset: false });
			}}
		/>
	</Dialog>
{/if}

{#if i && !i.plugin && mayRun(session.user)}
	<h2 class="mt-6 mb-2 font-semibold">Run a command</h2>
	{#key `${box}/${instance}`}
		<CommandForm {box} {instance} />
		<h2 class="mt-6 mb-2 font-semibold">Terminal</h2>
		<Terminal {box} {instance} />
	{/key}
{/if}

{#if !logs.gone}
	<UsageHistory of={{ box, instance }} />
	<h2 class="mt-6 mb-2 font-semibold">Logs</h2>
{/if}

<Problem problem={logs.problem} loadedAt={logs.data && logs.loadedAt} />

{#if logs.data?.length}
	<!-- Focusable, so that the keyboard can scroll it. -->
	<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
	<div
		bind:this={view}
		onscroll={() => {
			if (view) atEnd = view.scrollHeight - view.scrollTop - view.clientHeight < 20;
		}}
		role="region"
		aria-label="Log lines"
		tabindex="0"
		class="h-[70vh] overflow-auto rounded-lg border border-stone-200 bg-white p-3 font-mono text-xs dark:border-stone-800 dark:bg-stone-900"
	>
		{#each logs.data as l (l.key)}
			{#if l.gap}<p class="my-1 text-stone-500 dark:text-stone-400">Some lines are missing here: there were too many at once.</p>{/if}
			<p class="flex gap-3">
				<span class="shrink-0 text-stone-500 dark:text-stone-400">{l.time ? formatDateTime(l.time) : ''}</span>
				<span class="whitespace-pre-wrap break-all {colors[l.stream] ?? ''}">{l.text}</span>
			</p>
		{/each}
	</div>
	<p class="mt-2 text-sm text-stone-500 dark:text-stone-400">
		New lines appear every few seconds.{#if !atEnd} Scroll to the end to follow them.{/if}
	</p>
{:else if logs.data}
	<p class="text-sm text-stone-500 dark:text-stone-400">This instance has not logged anything yet.</p>
{:else if !logs.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
