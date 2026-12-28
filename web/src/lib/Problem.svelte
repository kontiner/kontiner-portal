<script lang="ts">
	import { formatDateTime } from '#lib/time.ts';

	/** loadedAt is set when older data is still shown below. */
	let { problem, loadedAt }: { problem: string; loadedAt?: string } = $props();
</script>

{#if problem}
	<p
		role="alert"
		class="mb-4 rounded-md border border-red-300 bg-red-50 px-3 py-2 text-sm text-red-900 dark:border-red-900 dark:bg-red-950 dark:text-red-100"
	>
		{problem}
		{#if loadedAt}What is shown below is from {formatDateTime(loadedAt)}.{/if}
	</p>
{/if}
