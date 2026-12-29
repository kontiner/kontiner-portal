<script lang="ts">
	import '../app.css';
	import { page } from '$app/state';
	import { Button, Tooltip } from 'bits-ui';
	import CertificateNotice from '#lib/CertificateNotice.svelte';
	import SignIn from '#lib/SignIn.svelte';
	import type { User } from '#lib/api.ts';
	import { load, seesNodes, session, signOut } from '#lib/session.svelte.ts';
	import { button } from '#lib/styles.ts';
	import type { LayoutProps } from './$types';

	const isAdmin = (u: User) => u.role === 'admin';
	const pages = [
		{ path: '/', name: 'Boxes', shown: () => true },
		{ path: '/nodes', name: 'Nodes', shown: seesNodes },
		{ path: '/alerts', name: 'Alerts', shown: isAdmin },
		{ path: '/users', name: 'Users', shown: isAdmin },
		{ path: '/activity', name: 'Activity', shown: isAdmin }
	];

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
		<!-- In a narrow window the pages go on a line of their own. -->
		<div class="mx-auto flex max-w-6xl flex-wrap items-center gap-2 px-4 py-3 sm:flex-nowrap">
			<img src="/favicon.svg" alt="" class="size-6" />
			<span class="font-semibold whitespace-nowrap">Kontiner Portal</span>
			{#if session.user && !session.user.mustChangePassword}
				<nav class="order-last flex w-full flex-wrap gap-x-4 gap-y-1 text-sm sm:order-none sm:ml-4 sm:w-auto sm:flex-nowrap">
					{#each pages.filter((p) => session.user && p.shown(session.user)) as p (p.path)}
						<a
							href={p.path}
							aria-current={page.url.pathname === p.path ? 'page' : undefined}
							class="text-stone-500 hover:underline aria-[current]:font-medium aria-[current]:text-stone-900 dark:text-stone-400 dark:aria-[current]:text-stone-100"
							>{p.name}</a
						>
					{/each}
				</nav>
			{/if}
			{#if session.user}
				<!-- A basis of 0, so that a long name is cut off and does not wrap the line. -->
				<span class="flex min-w-0 flex-1 flex-col text-right text-xs sm:flex-row sm:justify-end sm:gap-1 sm:text-sm">
					<span class="truncate" title={session.user.name}>{session.user.name}</span>
					<span class="text-stone-500 dark:text-stone-400">{session.user.role}</span>
				</span>
				<Button.Root onclick={() => attempt(signOut)} class={[button, 'whitespace-nowrap']}>Sign out</Button.Root>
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
			{#if isAdmin(session.user)}<CertificateNotice />{/if}
			{@render children()}
		{:else if session.user !== undefined}
			<SignIn />
		{/if}
	</main>
</Tooltip.Provider>
