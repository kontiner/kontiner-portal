<script lang="ts">
	import { Button } from 'bits-ui';
	import Table from '#lib/Table.svelte';

	interface Props {
		title: string;
		empty: string;
		names: string[];
		/** Whose values these are, and at which revision or version: a shown value is hidden when it changes. */
		of: string;
		at: string | number;
		/** Missing when the user may not see values. `at` is where the value is from. */
		reveal?: (name: string) => Promise<{ value: string; at: string | number }>;
	}
	let { title, empty, names, of, at, reveal }: Props = $props();

	let shown = $state.raw<{ of?: string; at?: string | number; values: Record<string, string> }>({ values: {} });
	const values = $derived(shown.of === of && shown.at === at ? shown.values : {});
	let problem = $state('');
	$effect(() => {
		void of;
		problem = '';
	});

	async function show(name: string) {
		problem = '';
		const whose = of;
		try {
			const { value, at: from } = await reveal!(name);
			if (whose === of) shown = { of, at: from, values: { ...(from === at ? values : {}), [name]: value } };
		} catch (err) {
			if (whose === of) problem = err instanceof Error ? err.message : 'Something went wrong.';
		}
	}

	function hide(name: string) {
		const { [name]: _, ...rest } = values;
		shown = { of, at, values: rest };
	}
</script>

<Table {title} {empty} columns={['Name', 'Value']} items={names.map((name) => ({ name }))}>
	{#snippet row(v)}
		<th scope="row" class="wrap-anywhere"><code>{v.name}</code></th>
		<td>
			{#if v.name in values}
				{#if values[v.name] === ''}<span class="text-stone-500 dark:text-stone-400">Empty</span>{:else}<code class="wrap-anywhere whitespace-pre-wrap">{values[v.name]}</code>{/if}
				<Button.Root class="ml-2 text-xs hover:underline" aria-label="Hide {v.name}" onclick={() => hide(v.name)}>Hide</Button.Root>
			{:else}
				<span class="text-stone-500 dark:text-stone-400">Hidden</span>
				{#if reveal}<Button.Root class="ml-2 text-xs hover:underline" aria-label="Show {v.name}" onclick={() => show(v.name)}>Show</Button.Root>{/if}
			{/if}
		</td>
	{/snippet}
</Table>
{#if problem}<p role="alert" class="mt-2 text-sm text-red-700 dark:text-red-400">{problem}</p>{/if}
