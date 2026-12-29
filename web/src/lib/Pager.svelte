<script lang="ts">
	import { Button } from 'bits-ui';
	import { rangeOf, type Page } from '#lib/page.ts';
	import { button } from '#lib/styles.ts';

	let { of, what, onpage }: { of: Page; /** What is listed, such as Boxes. */ what: string; onpage: (page: number) => void } = $props();
	const more = $derived(of.page * of.pageSize < of.total);
</script>

{#if of.total > 0}
	<nav aria-label="Pages of {what}" class="mt-3 flex flex-wrap items-center gap-3 text-sm">
		<span aria-live="polite" class="text-stone-500 tabular-nums dark:text-stone-400">{rangeOf(of)}</span>
		{#if of.total > of.pageSize}
			<span class="ml-auto flex gap-3">
				<Button.Root type="button" disabled={of.page === 1} onclick={() => onpage(of.page - 1)} class={button}>Previous</Button.Root>
				<Button.Root type="button" disabled={!more} onclick={() => onpage(of.page + 1)} class={button}>Next</Button.Root>
			</span>
		{/if}
	</nav>
{/if}
