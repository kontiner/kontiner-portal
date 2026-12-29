<script lang="ts">
	import { page } from '$app/state';
	import ManifestEditor from '#lib/ManifestEditor.svelte';

	/** The Box to edit, or '' to start from nothing. */
	const box = $derived(page.url.searchParams.get('box') ?? '');
</script>

<svelte:head><title>Apply manifest · Kontiner Portal</title></svelte:head>

<!-- Another Box is another text. -->
{#key box}<ManifestEditor from={box} />{/key}
