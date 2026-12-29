<script lang="ts">
	import { getCertificate } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { formatDateTime } from '#lib/time.ts';

	// Without an answer there is no notice: the pages say what is wrong.
	const certificate = new Polled(getCertificate, 3_600_000);
	$effect(() => certificate.start());
</script>

{#if certificate.data?.renew}
	<p role="status" class="mb-4 text-sm text-amber-800 dark:text-amber-300">
		{#if certificate.data.expired}
			The portal's certificate expired, so it cannot use the cluster.
		{:else}
			The portal's certificate expires {formatDateTime(certificate.data.expires)}. After that the portal cannot use the cluster.
		{/if}
		To renew it, an operator runs <code>kt setup portal</code>.
	</p>
{/if}
