<script lang="ts">
	import type { Status, Tone } from '#lib/status.ts';

	let { status }: { status: Status } = $props();

	const tones: Record<Tone, string> = {
		good: 'bg-teal-600',
		busy: 'bg-amber-500',
		bad: 'bg-red-600'
	};
</script>

<span class="mr-2 inline-block size-2 rounded-full {tones[status.tone]}"></span>{status.label}
