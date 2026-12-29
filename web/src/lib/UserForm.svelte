<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import Pager from '#lib/Pager.svelte';
	import { addUser, changeUser, listBoxes, missingBoxes, type Account, type BoxPage, type Role } from '#lib/api.ts';
	import { button, field } from '#lib/styles.ts';

	let {
		user,
		onsaved,
		oncancel
	}: {
		/** The user to change; undefined adds one. */
		user?: Account;
		/** password is set for a new user. */
		onsaved: (name: string, password?: string) => void;
		oncancel: () => void;
	} = $props();

	const roles: { role: Role; about: string }[] = [
		{ role: 'viewer', about: 'Sees Boxes, usage, and logs' },
		{ role: 'operator', about: 'Also changes workloads, Secrets, and Configs' },
		{ role: 'admin', about: 'Everything, on every Box' }
	];

	// The form starts from the user as it was when it opened.
	// svelte-ignore state_referenced_locally
	const start = user;
	let name = $state(start?.name ?? '');
	let role = $state<Role>(start?.role ?? 'viewer');
	let limited = $state(start !== undefined && start.boxes !== null);
	let boxes = $state<string[]>(start?.boxes ?? []);
	let disabled = $state(start?.disabled ?? false);
	let problem = $state('');
	let busy = $state(false);

	let search = $state('');
	let number = $state(1);
	let found = $state<BoxPage>();
	let unknown = $state(false); // the Boxes could not be loaded
	// A Box in the user's list stays in it when it does not exist now.
	let missing = $state<string[]>([]);
	const part = $derived(search.trim().toLowerCase());
	const gone = $derived(number === 1 ? missing.filter((b) => b.includes(part)) : []);

	$effect(() => {
		if (limited && start?.boxes?.length) missingBoxes(start.name).then((names) => (missing = names), () => (unknown = true));
	});
	$effect(() => {
		if (!limited) return;
		const query = { search: part, page: number };
		const stop = new AbortController();
		const load = async () => {
			try {
				const page = await listBoxes(query, stop.signal);
				if (stop.signal.aborted) return;
				found = page;
				unknown = false;
			} catch {
				if (!stop.signal.aborted) unknown = true;
			}
		};
		const timer = setTimeout(load, part ? 200 : 0); // not for every letter
		return () => {
			stop.abort();
			clearTimeout(timer);
		};
	});
	// Not bind:group, which forgets a Box whose checkbox goes away.
	const choose = (box: string, on: boolean) => (boxes = on ? [...boxes, box] : boxes.filter((b) => b !== box));
	const endsSession = $derived(
		start !== undefined && !start.disabled && (role !== start.role || disabled)
	);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		problem = '';
		busy = true;
		const allowed = role !== 'admin' && limited ? boxes : null;
		try {
			if (start) {
				await changeUser({ name: start.name, role, boxes: allowed, disabled });
				onsaved(start.name);
			} else {
				onsaved(name.trim(), await addUser(name.trim(), role, allowed));
			}
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		} finally {
			busy = false;
		}
	}
</script>

{#snippet choice(box: string, gone = false)}
	<label class="flex items-center gap-2 py-0.5">
		<input type="checkbox" checked={boxes.includes(box)} onchange={(e) => choose(box, e.currentTarget.checked)} />
		{box}
		{#if gone}<span class="text-stone-500 dark:text-stone-400">does not exist now</span>{/if}
	</label>
{/snippet}

<form onsubmit={submit} class="flex flex-col gap-4 text-sm">
	{#if !start}
		<div>
			<Label.Root for="user-name" class="mb-1 block">User name</Label.Root>
			<input id="user-name" bind:value={name} required autocomplete="off" autocapitalize="none" class={field} />
		</div>
	{/if}
	<fieldset>
		<legend class="mb-1">Role</legend>
		{#each roles as r (r.role)}
			<label class="flex items-baseline gap-2 py-0.5">
				<input type="radio" name="role" value={r.role} bind:group={role} />
				{r.role}
				<span class="text-stone-500 dark:text-stone-400">{r.about}</span>
			</label>
		{/each}
	</fieldset>
	{#if role !== 'admin'}
		<fieldset>
			<legend class="mb-1">Boxes</legend>
			<label class="flex items-center gap-2 py-0.5">
				<input type="radio" name="limited" value={false} bind:group={limited} /> Every Box
			</label>
			<label class="flex items-center gap-2 py-0.5">
				<input type="radio" name="limited" value={true} bind:group={limited} /> Only these
			</label>
			{#if limited}
				{#if found?.all || missing.length}
					<div class="mt-1 ml-6 flex items-center gap-3">
						<!-- Enter must not save the form. -->
						<input
							type="search"
							bind:value={search}
							oninput={() => (number = 1)}
							onkeydown={(e) => e.key === 'Enter' && e.preventDefault()}
							placeholder="Search Boxes"
							aria-label="Search Boxes"
							autocomplete="off"
							class={field}
						/>
						<span class="whitespace-nowrap text-stone-500 dark:text-stone-400">{boxes.length} chosen</span>
					</div>
				{/if}
				<div class="mt-1 ml-6 max-h-40 overflow-y-auto">
					{#each gone as b (b)}{@render choice(b, true)}{/each}
					{#each found?.items ?? [] as b (b.name)}{@render choice(b.name)}{/each}
					{#if found && !found.total && !gone.length}
						<p class="text-stone-500 dark:text-stone-400">{found.all || missing.length ? `No Box has “${search.trim()}” in its name.` : 'There are no Boxes to choose from.'}</p>
					{:else if !found && !unknown}
						<p class="text-stone-500 dark:text-stone-400">Loading…</p>
					{/if}
				</div>
				{#if found}<div class="ml-6"><Pager of={found} what="Boxes" onpage={(page) => (number = page)} /></div>{/if}
				{#if unknown}
					<p class="mt-1 text-stone-500 dark:text-stone-400">The cluster's list of Boxes could not be loaded.</p>
				{/if}
			{/if}
		</fieldset>
	{/if}
	{#if start}
		<label class="flex items-center gap-2"><input type="checkbox" bind:checked={disabled} /> Disabled: cannot sign in</label>
	{/if}
	{#if endsSession}<p class="text-amber-700 dark:text-amber-400">Saving signs {start?.name} out.</p>{/if}
	{#if problem}<p role="alert" class="text-red-700 dark:text-red-400">{problem}</p>{/if}
	<div class="flex justify-end gap-3">
		<Button.Root type="button" onclick={oncancel} class={button}>Cancel</Button.Root>
		<Button.Root type="submit" disabled={busy} class={button}>{start ? 'Save' : 'Add user'}</Button.Root>
	</div>
</form>
