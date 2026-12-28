<script lang="ts">
	import '../app.css';
	import { Button, Tooltip } from 'bits-ui';
	import SignIn from '#lib/SignIn.svelte';
	import { load, session, signOut } from '#lib/session.svelte.ts';
	import { button } from '#lib/styles.ts';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();
	let problem = $state('');

	async function attempt(action: () => Promise<void>) {
		problem = '';
		try {
			await action();
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		}
	}

	attempt(load);
</script>

<Tooltip.Provider delayDuration={200}>
	<header class="border-b border-stone-200 dark:border-stone-800">
		<div class="mx-auto flex max-w-6xl items-center gap-2 px-4 py-3">
			<img src="/favicon.svg" alt="" class="size-6" />
			<span class="font-semibold">Kontiner Portal</span>
			{#if session.user}
				<span class="ml-auto text-sm">
					{session.user.name}
					<span class="text-stone-500 dark:text-stone-400">{session.user.role}</span>
				</span>
				<Button.Root onclick={() => attempt(signOut)} class={button}>Sign out</Button.Root>
			{/if}
		</div>
	</header>
	<main class="mx-auto max-w-6xl px-4 py-6">
		{#if problem}
			<p role="alert" class="mb-4 text-sm text-red-700 dark:text-red-400">
				{problem}
				{#if session.user === undefined}
					<Button.Root onclick={() => attempt(load)} class={button}>Try again</Button.Root>
				{/if}
			</p>
		{/if}
		{#if session.user && !session.user.mustChangePassword}
			{@render children()}
		{:else if session.user !== undefined}
			<SignIn />
		{/if}
	</main>
</Tooltip.Provider>
