<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { button, field } from '#lib/styles.ts';
	import { changePassword, session, signIn } from '#lib/session.svelte.ts';

	// The same form signs in, and asks for a new password at the first sign-in.
	const mustChange = $derived(session.user?.mustChangePassword ?? false);

	let name = $state('');
	let password = $state('');
	let next = $state('');
	let repeated = $state('');
	let problem = $state('');
	let busy = $state(false);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		problem = '';
		if (mustChange && next !== repeated) {
			problem = 'The new passwords are not the same.';
			return;
		}
		busy = true;
		try {
			if (mustChange) await changePassword(password, next);
			else await signIn(name.trim(), password);
			password = next = repeated = '';
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{mustChange ? 'New password' : 'Sign in'} · Kontiner Portal</title></svelte:head>

<form onsubmit={submit} class="mx-auto mt-10 flex max-w-xs flex-col gap-4">
	<h1 class="text-xl font-semibold">{mustChange ? 'Choose a new password' : 'Sign in'}</h1>
	{#if mustChange}
		<p class="text-sm text-stone-600 dark:text-stone-400">
			Use at least 12 characters. A few unrelated words work well.
		</p>
		<!-- Tells a password manager whose password this is. -->
		<input type="text" value={session.user?.name} autocomplete="username" readonly hidden />
	{:else}
		<div>
			<Label.Root for="name" class="mb-1 block text-sm">User name</Label.Root>
			<input id="name" bind:value={name} required autocomplete="username" autocapitalize="none" class={field} />
		</div>
	{/if}
	<div>
		<Label.Root for="password" class="mb-1 block text-sm">{mustChange ? 'Current password' : 'Password'}</Label.Root>
		<input id="password" type="password" bind:value={password} required autocomplete="current-password" class={field} />
	</div>
	{#if mustChange}
		<div>
			<Label.Root for="next" class="mb-1 block text-sm">New password</Label.Root>
			<input id="next" type="password" bind:value={next} required minlength="12" autocomplete="new-password" class={field} />
		</div>
		<div>
			<Label.Root for="repeated" class="mb-1 block text-sm">New password again</Label.Root>
			<input id="repeated" type="password" bind:value={repeated} required autocomplete="new-password" class={field} />
		</div>
	{/if}
	{#if problem}<p role="alert" class="text-sm text-red-700 dark:text-red-400">{problem}</p>{/if}
	<Button.Root type="submit" disabled={busy} class={button}>{mustChange ? 'Save' : 'Sign in'}</Button.Root>
</form>
