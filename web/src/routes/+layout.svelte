<script lang="ts">
	import '../app.css';
	import { Tooltip } from 'bits-ui';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();
</script>

<Tooltip.Provider delayDuration={200}>
	<header class="border-b border-stone-200 dark:border-stone-800">
		<div class="mx-auto flex max-w-6xl items-center gap-2 px-4 py-3">
			<img src="/favicon.svg" alt="" class="size-6" />
			<span class="font-semibold">Kontiner Portal</span>
		</div>
	</header>
	<main class="mx-auto max-w-6xl px-4 py-6">
		{@render children()}
	</main>
</Tooltip.Provider>
