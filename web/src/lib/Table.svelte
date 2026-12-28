<script lang="ts" generics="T extends { name: string } | { id: string }">
	import type { Snippet } from 'svelte';

	interface Props {
		title: string;
		/** Shown in place of a table without rows. */
		empty: string;
		columns: string[];
		/** Columns whose values are numbers. */
		numeric?: string[];
		items: T[];
		/** The cells of one row. */
		row: Snippet<[T]>;
	}
	let { title, empty, columns, numeric = [], items, row }: Props = $props();
</script>

<h2 class="mt-6 mb-2 font-semibold">{title}</h2>
{#if items.length === 0}
	<p class="text-sm text-stone-500 dark:text-stone-400">{empty}</p>
{:else}
	<div class="overflow-x-auto rounded-lg border border-stone-200 bg-white dark:border-stone-800 dark:bg-stone-900">
		<table
			class="w-full text-left text-sm [&_small]:block [&_small]:text-xs [&_small]:text-stone-500 dark:[&_small]:text-stone-400 [&_td]:px-4 [&_td]:py-2 [&_th]:px-4 [&_th]:py-2 [&_th]:font-medium"
		>
			<thead class="border-b border-stone-200 text-stone-500 dark:border-stone-800 dark:text-stone-400">
				<tr>
					{#each columns as c (c)}<th scope="col" class={{ 'text-right': numeric.includes(c) }}>{c}</th>{/each}
				</tr>
			</thead>
			<tbody class="divide-y divide-stone-100 dark:divide-stone-800">
				{#each items as item ('id' in item ? item.id : item.name)}<tr class="align-top">{@render row(item)}</tr>{/each}
			</tbody>
		</table>
	</div>
{/if}
