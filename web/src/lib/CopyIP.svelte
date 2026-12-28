<script lang="ts">
	import { Button } from 'bits-ui';

	let { ip }: { ip?: string } = $props();
	let copied = $state('');

	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			copied = text;
			setTimeout(() => (copied = ''), 2000);
		} catch {
			// The browser refused; the address can still be selected.
		}
	}
</script>

{#if ip}
	<code>{ip}</code>
	<Button.Root onclick={() => copy(ip)} aria-label="Copy {ip}" class="ml-1 text-xs text-stone-500 hover:underline dark:text-stone-400">
		{copied === ip ? 'Copied' : 'Copy'}
	</Button.Root>
{:else}
	<span class="text-stone-500 dark:text-stone-400">Unknown</span>
{/if}
