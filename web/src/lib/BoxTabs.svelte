<script lang="ts">
	import { page } from '$app/state';

	let { box }: { box: string } = $props();
	const tabs = $derived([
		{ path: `/boxes/${box}`, name: 'Overview' },
		{ path: `/boxes/${box}/history`, name: 'History' },
		{ path: `/boxes/${box}/events`, name: 'Recent events' }
	]);
</script>

<nav aria-label="Box" class="mb-4 flex gap-4 border-b border-stone-200 text-sm dark:border-stone-800">
	{#each tabs as t (t.path)}
		<a
			href={t.path}
			aria-current={page.url.pathname === t.path ? 'page' : undefined}
			class="-mb-px border-b-2 border-transparent pb-2 text-stone-500 hover:underline aria-[current]:border-current aria-[current]:font-medium aria-[current]:text-stone-900 dark:text-stone-400 dark:aria-[current]:text-stone-100"
			>{t.name}</a
		>
	{/each}
</nav>
