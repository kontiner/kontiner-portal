<script lang="ts">
	import { Button } from 'bits-ui';
	import { listActivity, listUsers, type Activity } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { button, field } from '#lib/styles.ts';
	import { formatAgo, formatDateTime } from '#lib/time.ts';

	let user = $state('');
	let names = $state<string[]>([]);
	let entries = $state<Activity[]>();
	let more = $state(false);
	let problem = $state('');
	let now = $state(Date.now());
	let latest = 0;

	const isAdmin = $derived(session.user?.role === 'admin');

	/** Loads the newest entries, or with older the page after the last one. */
	async function load(of: string, older = false) {
		const request = ++latest;
		try {
			const page = await listActivity(of, older ? entries?.at(-1)?.id : 0);
			if (request !== latest) return; // another user was chosen meanwhile
			entries = older ? [...(entries ?? []), ...page.items] : page.items;
			more = page.more;
			problem = '';
			now = Date.now();
		} catch (err) {
			if (request === latest) problem = err instanceof Error ? err.message : 'Something went wrong.';
		}
	}

	$effect(() => {
		if (isAdmin) load(user);
	});
	$effect(() => {
		// Without the list, the filter offers no names; the log still works.
		if (isAdmin) listUsers().then((users) => (names = users.map((u) => u.name)), () => {});
	});
</script>

<svelte:head><title>Activity · Kontiner Portal</title></svelte:head>

{#if !isAdmin}
	<p class="text-sm">Only an admin can see the activity log.</p>
{:else}
	<div class="mb-4 flex flex-wrap items-center gap-3">
		<h1 class="text-xl font-semibold">Activity</h1>
		<div class="ml-auto w-48">
			<select bind:value={user} aria-label="User" class={field}>
				<option value="">Every user</option>
				{#each names as n (n)}<option value={n}>{n}</option>{/each}
			</select>
		</div>
		<Button.Root onclick={() => load(user)} class={button}>Refresh</Button.Root>
	</div>
	{#if problem}<p role="alert" class="mb-4 text-sm text-red-700 dark:text-red-400">{problem}</p>{/if}
	{#if entries?.length}
		<div class="overflow-x-auto rounded-lg border border-stone-200 bg-white dark:border-stone-800 dark:bg-stone-900">
			<table class="w-full text-left text-sm">
				<thead class="border-b border-stone-200 text-stone-500 dark:border-stone-800 dark:text-stone-400">
					<tr>
						<th scope="col" class="px-4 py-2 font-medium">Time</th>
						<th scope="col" class="px-4 py-2 font-medium">User</th>
						<th scope="col" class="px-4 py-2 font-medium">Action</th>
						<th scope="col" class="px-4 py-2 font-medium">Target</th>
						<th scope="col" class="px-4 py-2 font-medium">Result</th>
						<th scope="col" class="px-4 py-2 font-medium">From</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-stone-100 dark:divide-stone-800">
					{#each entries as e (e.id)}
						<tr class="align-top">
							<td class="px-4 py-2 whitespace-nowrap">
								{formatDateTime(e.at)}
								<span class="block text-xs text-stone-500 dark:text-stone-400">{formatAgo(e.at, now)}</span>
							</td>
							<td class="px-4 py-2">{e.user}</td>
							<td class="px-4 py-2">{e.action}</td>
							<td class="px-4 py-2">{e.target}</td>
							<td class="px-4 py-2 break-words {e.result.startsWith('refused') ? 'text-red-700 dark:text-red-400' : ''}">{e.result}</td>
							<td class="px-4 py-2 whitespace-nowrap">{e.source}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
		{#if more}
			<div class="mt-4 text-center"><Button.Root onclick={() => load(user, true)} class={button}>Show older</Button.Root></div>
		{/if}
	{:else if entries}
		<p class="text-sm text-stone-500 dark:text-stone-400">Nothing yet.</p>
	{:else if !problem}
		<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
	{/if}
{/if}
