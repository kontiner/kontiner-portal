<script lang="ts">
	import { Button } from 'bits-ui';
	import Dialog from '#lib/Dialog.svelte';
	import EnvironmentForm from '#lib/EnvironmentForm.svelte';
	import HiddenValues from '#lib/HiddenValues.svelte';
	import Problem from '#lib/Problem.svelte';
	import { getEnvironment, revealVariable } from '#lib/api.ts';
	import { Polled } from '#lib/polled.svelte.ts';
	import { button } from '#lib/styles.ts';

	interface Props {
		box: string;
		name: string;
		/** The user may see values. */
		reveals: boolean;
		/** The user may change them. */
		changeable: boolean;
		onchange: () => void;
	}
	let { box, name, reveals, changeable, onchange }: Props = $props();

	const environment = $derived.by(() => {
		const [inBox, of] = [box, name];
		return new Polled((signal) => getEnvironment(inBox, of, signal), 10_000);
	});
	$effect(() => environment.start());

	let editing = $state(false);
	let opened = $state(0);
	$effect(() => {
		void [box, name]; // another workload starts afresh
		editing = false;
	});

	async function reveal(variable: string) {
		const at = environment.data!.revision;
		return { value: (await revealVariable(box, name, variable)).value, at };
	}
</script>

{#if environment.data}
	<HiddenValues
		title="Environment"
		empty="This workload sets no variables of its own."
		names={environment.data.names}
		of="{box}/{name}"
		at={environment.data.revision}
		reveal={reveals ? reveal : undefined}
	/>
	<p class="mt-2 text-xs text-stone-500 dark:text-stone-400">
		Without the variables from Configs and Secrets.{#if reveals}{' '}The activity log records who shows a value, not the value.{/if}
	</p>
	{#if changeable}
		<Button.Root onclick={() => { opened++; editing = true; }} class={[button, 'mt-3']}>Change environment</Button.Root>
		<Dialog bind:open={editing} title="Change the environment of {name}">
			{#key opened}
				<EnvironmentForm {box} {name} environment={environment.data} onchange={() => { environment.load(); onchange(); }} onclose={() => (editing = false)} />
			{/key}
		</Dialog>
	{/if}
{:else if environment.problem}
	<h2 class="mt-6 mb-2 font-semibold">Environment</h2>
	<Problem problem={environment.problem} />
{/if}
