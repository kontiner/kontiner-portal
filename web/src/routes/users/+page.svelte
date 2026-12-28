<script lang="ts">
	import { Button } from 'bits-ui';
	import Dialog from '#lib/Dialog.svelte';
	import UserForm from '#lib/UserForm.svelte';
	import { deleteUser, listBoxes, listUsers, resetPassword, type Account } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';
	import { button } from '#lib/styles.ts';

	type Step =
		| { kind: 'form'; user?: Account }
		| { kind: 'reset' | 'delete'; user: Account }
		| { kind: 'password'; name: string; password: string };

	let users = $state<Account[]>();
	let boxNames = $state<string[]>();
	let problem = $state('');
	let step = $state<Step>();
	let stepProblem = $state('');
	let busy = $state(false);

	// The server decides; this only avoids a page that cannot work.
	const isAdmin = $derived(session.user?.role === 'admin');

	async function load() {
		try {
			users = await listUsers();
			problem = '';
		} catch (err) {
			problem = message(err);
		}
	}

	const message = (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.');

	async function openForm(user?: Account) {
		boxNames = await listBoxes().then(
			(boxes) => boxes.map((b) => b.name),
			() => undefined
		);
		step = { kind: 'form', user };
	}

	function ask(kind: 'reset' | 'delete', user: Account) {
		stepProblem = '';
		step = { kind, user };
	}

	async function confirm() {
		if (step?.kind !== 'reset' && step?.kind !== 'delete') return;
		const { kind, user } = step;
		busy = true;
		stepProblem = '';
		try {
			if (kind === 'reset') {
				step = { kind: 'password', name: user.name, password: await resetPassword(user.name) };
			} else {
				await deleteUser(user.name);
				step = undefined;
			}
			await load();
		} catch (err) {
			stepProblem = message(err);
		} finally {
			busy = false;
		}
	}

	function saved(name: string, password?: string) {
		step = password === undefined ? undefined : { kind: 'password', name, password };
		load();
	}

	const title = $derived.by(() => {
		switch (step?.kind) {
			case 'form':
				return step.user ? `Change ${step.user.name}` : 'Add a user';
			case 'reset':
				return `Reset the password of ${step.user.name}?`;
			case 'delete':
				return `Delete ${step.user.name}?`;
			case 'password':
				return `Password for ${step.name}`;
			default:
				return '';
		}
	});

	$effect(() => {
		if (isAdmin) load();
	});
</script>

<svelte:head><title>Users · Kontiner Portal</title></svelte:head>

{#if !isAdmin}
	<p class="text-sm">Only an admin can manage users.</p>
{:else}
	<div class="mb-4 flex items-center gap-3">
		<h1 class="text-xl font-semibold">Users</h1>
		{#if users}<span class="text-sm text-stone-500 dark:text-stone-400">{users.length}</span>{/if}
		<Button.Root onclick={() => openForm()} class={[button, 'ml-auto']}>Add user</Button.Root>
	</div>
	{#if problem}<p role="alert" class="mb-4 text-sm text-red-700 dark:text-red-400">{problem}</p>{/if}
	{#if users}
		<!-- relative keeps the hidden heading inside: it would widen the page. -->
		<div class="relative overflow-x-auto rounded-lg border border-stone-200 bg-white dark:border-stone-800 dark:bg-stone-900">
			<table class="w-full text-left text-sm">
				<thead class="border-b border-stone-200 text-stone-500 dark:border-stone-800 dark:text-stone-400">
					<tr>
						<th scope="col" class="px-4 py-2 font-medium">Name</th>
						<th scope="col" class="px-4 py-2 font-medium">Role</th>
						<th scope="col" class="px-4 py-2 font-medium">Boxes</th>
						<th scope="col" class="px-4 py-2 font-medium">Status</th>
						<th scope="col" class="px-4 py-2"><span class="sr-only">Actions</span></th>
					</tr>
				</thead>
				<tbody class="divide-y divide-stone-100 dark:divide-stone-800">
					{#each users as u (u.name)}
						<tr class={u.disabled ? 'text-stone-500 dark:text-stone-400' : ''}>
							<th scope="row" class="px-4 py-2 font-medium">{u.name}</th>
							<td class="px-4 py-2">{u.role}</td>
							<td class="px-4 py-2">{u.boxes === null ? 'every Box' : u.boxes.join(', ') || 'none'}</td>
							<td class="px-4 py-2">
								{u.disabled ? 'Disabled' : u.mustChangePassword ? 'Has a first password' : 'Active'}
							</td>
							<td class="px-4 py-2 text-right whitespace-nowrap">
								<Button.Root onclick={() => openForm(u)} aria-label="Change {u.name}" class={button}>Change</Button.Root>
								<Button.Root onclick={() => ask('reset', u)} aria-label="Reset the password of {u.name}" class={button}>Reset password</Button.Root>
								<Button.Root onclick={() => ask('delete', u)} aria-label="Delete {u.name}" class={button}>Delete</Button.Root>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{:else if !problem}
		<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
	{/if}
{/if}

<Dialog bind:open={() => step !== undefined, (open) => { if (!open) step = undefined; }} {title}>
	{#if step?.kind === 'form'}
		<UserForm user={step.user} {boxNames} onsaved={saved} oncancel={() => (step = undefined)} />
	{:else if step?.kind === 'password'}
		<div class="flex flex-col gap-4 text-sm">
			<p>Give this password to {step.name}. It is shown only now, and must be changed at the next sign-in.</p>
			<code class="rounded-md bg-stone-100 px-3 py-2 text-base select-all dark:bg-stone-800">{step.password}</code>
			<div class="text-right"><Button.Root onclick={() => (step = undefined)} class={button}>Done</Button.Root></div>
		</div>
	{:else if step}
		<div class="flex flex-col gap-4 text-sm">
			<p>
				{step.kind === 'reset'
					? 'Their current password stops working and they are signed out. You get a new password to give them.'
					: 'They are signed out and cannot sign in again. The activity log keeps their name.'}
			</p>
			{#if stepProblem}<p role="alert" class="text-red-700 dark:text-red-400">{stepProblem}</p>{/if}
			<div class="flex justify-end gap-3">
				<Button.Root onclick={() => (step = undefined)} class={button}>Cancel</Button.Root>
				<Button.Root onclick={confirm} disabled={busy} class={button}>{step.kind === 'reset' ? 'Reset password' : 'Delete'}</Button.Root>
			</div>
		</div>
	{/if}
</Dialog>
