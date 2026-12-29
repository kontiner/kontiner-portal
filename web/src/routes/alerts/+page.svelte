<script lang="ts">
	import { Button } from 'bits-ui';
	import AlertsForm from '#lib/AlertsForm.svelte';
	import Dialog from '#lib/Dialog.svelte';
	import { getAlerts, testAlerts, type Alert, type Channel } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { session } from '#lib/session.svelte.ts';
	import { button } from '#lib/styles.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';

	const isAdmin = $derived(session.user?.role === 'admin');
	const alerts = new Polled(getAlerts, 10_000);
	$effect(() => (isAdmin ? alerts.start() : undefined));

	const titles: Record<Alert['kind'], string> = {
		node_silent: 'Node stopped reporting',
		node_disk: 'Disk almost full',
		certificate: 'Certificate expires',
		workload_ready: 'Too few ready instances',
		workload_memory: 'Memory almost full',
		rollout_failed: 'Rollout failed',
		workload_oom: 'Out of memory'
	};
	function href(a: Alert): string {
		const [box, workload] = a.target.split('/').map(encodeURIComponent);
		if (a.kind === 'certificate') return '';
		if (a.kind === 'node_silent' || a.kind === 'node_disk') return `/nodes/${box}`;
		// Of a CronJob, there is no page of its own.
		return workload && a.kind !== 'workload_oom' ? `/boxes/${box}/workloads/${workload}` : `/boxes/${box}`;
	}
	const channels: Record<Channel, string> = { email: 'Email', webhook: 'Webhook' };
	const settings = $derived(alerts.data?.settings);
	const sends = $derived(!!settings && (settings.mail.host !== '' || settings.webhookHost !== ''));

	let editing = $state(false);
	let testing = $state(false);
	let tested = $state<string[]>([]);
	let problem = $state('');

	async function test() {
		testing = true;
		tested = [];
		problem = '';
		try {
			const result = await testAlerts();
			tested = (Object.keys(result) as Channel[]).map((c) => `${channels[c]}: ${result[c] ? `not sent, ${result[c]}` : 'test sent'}`);
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		} finally {
			testing = false;
		}
	}
</script>

<svelte:head><title>Alerts · Kontiner Portal</title></svelte:head>

{#if !isAdmin}
	<p class="text-sm">Only an admin can see the alerts.</p>
{:else}
	<div class="mb-4 flex flex-wrap items-center gap-3">
		<h1 class="text-xl font-semibold">Alerts</h1>
		{#if alerts.data}<span class="text-sm text-stone-500 dark:text-stone-400">{alerts.data.active.length}</span>{/if}
		<span class="ml-auto flex gap-3">
			{#if sends}<Button.Root onclick={test} disabled={testing} class={button}>Send a test</Button.Root>{/if}
			<Button.Root onclick={() => (editing = true)} disabled={!settings} class={button}>Settings</Button.Root>
		</span>
	</div>
	{#if problem || alerts.problem}<p role="alert" class="mb-4 text-sm text-red-700 dark:text-red-400">{problem || alerts.problem}</p>{/if}
	<div role="status" class="text-sm wrap-anywhere">
		{#each tested as line (line)}<p class="mb-4">{line}</p>{/each}
	</div>
	{#if alerts.data && settings}
		{#each Object.entries(alerts.data.problems) as [channel, why] (channel)}
			<p role="alert" class="mb-4 text-sm wrap-anywhere text-red-700 dark:text-red-400">
				{channels[channel as Channel]} does not work: {why}. Messages wait for up to a day and are tried again.
			</p>
		{/each}
		{#if !sends}<p class="mb-4 text-sm text-amber-800 dark:text-amber-300">Alerts show only here: neither email nor a webhook is set up.</p>{/if}
		{#if alerts.data.active.length}
			<ul class="mb-6 divide-y divide-stone-100 rounded-lg border border-stone-200 bg-white text-sm dark:divide-stone-800 dark:border-stone-800 dark:bg-stone-900">
				{#each alerts.data.active as a (a.id)}
					<li class="px-4 py-3">
						<p class="font-medium wrap-anywhere">{titles[a.kind]}: {#if href(a)}<a href={href(a)} class="underline">{a.target}</a>{:else}{a.target}{/if}</p>
						<p class="wrap-anywhere">{a.detail}</p>
						<p class="text-stone-500 dark:text-stone-400" title={formatDateTime(a.startedAt)}>Noticed {formatAgo(a.startedAt, alerts.now)}</p>
					</li>
				{/each}
			</ul>
		{:else}
			<p class="mb-6 text-sm">No problems now.</p>
		{/if}
		<p class="text-sm text-stone-500 dark:text-stone-400">
			An alert starts when:
		</p>
		<ul class="mt-1 list-disc pl-5 text-sm text-stone-500 dark:text-stone-400">
			<li>a node has not reported for more than {settings.silentMinutes} min, or its disk is more than {settings.diskPercent}% full</li>
			<li>a workload has had too few ready instances for {settings.readyMinutes} min</li>
			<li>an instance uses more than {settings.memoryPercent}% of its memory limit</li>
			<li>a rollout fails</li>
			<li>an instance was killed for running out of memory; with a Kontiner that is too old to list it, this can go unnoticed</li>
			<li>the portal's certificate expires within {settings.certificateDays} days</li>
		</ul>
		<p class="mt-3 text-sm text-stone-500 dark:text-stone-400">
			While the portal is down, nothing is checked. While the master is down, only the certificate is.
		</p>
	{:else if !alerts.problem}
		<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
	{/if}
{/if}

<Dialog bind:open={editing} title="Alert settings">
	{#if settings}
		<AlertsForm
			{settings}
			onsaved={() => {
				editing = false;
				alerts.load();
			}}
			oncancel={() => (editing = false)}
		/>
	{/if}
</Dialog>
