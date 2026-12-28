<script lang="ts">
	import { page } from '$app/state';
	import { Button } from 'bits-ui';
	import Problem from '#lib/Problem.svelte';
	import StatusDot from '#lib/StatusDot.svelte';
	import UsageHistory from '#lib/UsageHistory.svelte';
	import { getBox } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { volumeStatus } from '#lib/status.ts';
	import { button } from '#lib/styles.ts';
	import { formatVolume } from '#lib/units.ts';

	const name = $derived(page.params.name ?? '');
	const volume = $derived(page.params.volume ?? '');
	// Another Box starts afresh, so one never shows another's data.
	const box = $derived.by(() => {
		const of = name;
		return new Polled((signal) => getBox(of, signal));
	});
	$effect(() => box.start());

	const v = $derived(box.data?.volumes.find((v) => v.name === volume));
</script>

<svelte:head><title>{volume} · {name} · Kontiner Portal</title></svelte:head>

<nav aria-label="Breadcrumb" class="text-sm text-stone-500 dark:text-stone-400">
	<a href="/" class="hover:underline">Boxes</a> /
	<a href="/boxes/{name}" class="hover:underline">{name}</a>
</nav>
<div class="mt-1 mb-4 flex flex-wrap items-center gap-3">
	<h1 class="text-xl font-semibold break-all">{volume}</h1>
	<Button.Root onclick={() => box.load()} class={[button, 'ml-auto']}>Refresh</Button.Root>
</div>

<Problem problem={box.problem} loadedAt={box.data && box.loadedAt} />

{#if v}
	<dl
		class="mb-6 flex flex-wrap gap-x-10 gap-y-3 text-sm [&_dt]:text-stone-500 dark:[&_dt]:text-stone-400 [&_small]:block [&_small]:text-xs [&_small]:text-stone-500 dark:[&_small]:text-stone-400"
	>
		<div><dt>Status</dt><dd><StatusDot status={volumeStatus(v)} /></dd></div>
		<div><dt>Space used</dt><dd>{formatVolume(v).used}<small>{formatVolume(v).limit}</small></dd></div>
		<div><dt>Node</dt><dd>{v.nodes.join(', ') || 'none'}</dd></div>
		<div>
			<dt>Used by</dt>
			<dd class="break-all">
				{#if v.usedBy}<a href="/boxes/{name}/instances/{v.usedBy}" class="hover:underline">{v.usedBy}</a>{:else}no running instance{/if}
			</dd>
		</div>
	</dl>
	<UsageHistory of={{ box: name, volume }} />
	<p class="mt-2 text-sm text-stone-500 dark:text-stone-400">
		This is of the copy on the volume’s current node, from when it was there. It needs a worker that measures volumes.
	</p>
{:else if box.data}
	<p class="text-sm">This Box has no such volume.</p>
{:else if !box.problem}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
