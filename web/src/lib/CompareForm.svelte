<script lang="ts">
	import { goto } from '$app/navigation';
	import { untrack } from 'svelte';
	import { comparePath } from './history.ts';
	import { button, field } from './styles.ts';

	interface Props {
		box: string;
		/** What the fields begin with. */
		from?: number;
		to?: number;
	}
	let { box, from, to }: Props = $props();
	// Only at first: a new revision must not replace what the user writes.
	let a = $state(untrack(() => from));
	let b = $state(untrack(() => to));

	function compare(e: SubmitEvent) {
		e.preventDefault();
		if (a && b) goto(comparePath(box, a, b));
	}
</script>

<form onsubmit={compare} class="flex flex-wrap items-end gap-3 text-sm">
	<label>Revision <input type="number" min="1" step="1" required bind:value={a} class={[field, 'max-w-28']} /></label>
	<label>and revision <input type="number" min="1" step="1" required bind:value={b} class={[field, 'max-w-28']} /></label>
	<button class={button}>Compare</button>
</form>
