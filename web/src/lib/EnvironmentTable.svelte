<script lang="ts">
	import { Button } from 'bits-ui';
	import Dialog from '#lib/Dialog.svelte';
	import EnvironmentForm from '#lib/EnvironmentForm.svelte';
	import Problem from '#lib/Problem.svelte';
	import Table from '#lib/Table.svelte';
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

	/** The values that the user asked for, of one revision of the Box. */
	let shown = $state<{ revision?: number; values: Record<string, string> }>({ values: {} });
	const values = $derived(shown.revision === environment.data?.revision ? shown.values : {});
	let problem = $state('');
	let editing = $state(false);
	let opened = $state(0);
	$effect(() => {
		void [box, name]; // another workload starts afresh
		shown = { values: {} };
		problem = '';
		editing = false;
	});

	async function show(variable: string) {
		problem = '';
		const [of, revision] = [environment, environment.data?.revision];
		try {
			const { value } = await revealVariable(box, name, variable);
			if (of === environment) shown = { revision, values: { ...values, [variable]: value } };
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		}
	}

	function hide(variable: string) {
		const { [variable]: _, ...rest } = values;
		shown = { revision: shown.revision, values: rest };
	}
</script>

{#if environment.data}
	<Table
		title="Environment"
		empty="This workload sets no variables of its own."
		columns={['Name', 'Value']}
		items={environment.data.names.map((n) => ({ name: n }))}
	>
		{#snippet row(v)}
			<th scope="row" class="wrap-anywhere"><code>{v.name}</code></th>
			<td>
				{#if v.name in values}
					{#if values[v.name] === ''}<span class="text-stone-500 dark:text-stone-400">Empty</span>{:else}<code class="wrap-anywhere whitespace-pre-wrap">{values[v.name]}</code>{/if}
					<Button.Root class="ml-2 text-xs hover:underline" aria-label="Hide {v.name}" onclick={() => hide(v.name)}>Hide</Button.Root>
				{:else}
					<span class="text-stone-500 dark:text-stone-400">Hidden</span>
					{#if reveals}<Button.Root class="ml-2 text-xs hover:underline" aria-label="Show {v.name}" onclick={() => show(v.name)}>Show</Button.Root>{/if}
				{/if}
			</td>
		{/snippet}
	</Table>
	<p class="mt-2 text-xs text-stone-500 dark:text-stone-400">
		Without the variables from Configs and Secrets.{#if reveals}{' '}The activity log records who shows a value, not the value.{/if}
	</p>
	{#if problem}<p role="alert" class="mt-2 text-sm text-red-700 dark:text-red-400">{problem}</p>{/if}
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
