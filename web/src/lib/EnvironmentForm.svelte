<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { ApiError, getEnvironment, revealVariable, setEnvironment, type Environment, type Operation } from '#lib/api.ts';
	import { goneFrom, keepExisting, nothing, problemOf, request, toYAML, type Edits } from '#lib/environment.ts';
	import { follow } from '#lib/operation.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import RollbackForm from '#lib/RollbackForm.svelte';
	import { button, field } from '#lib/styles.ts';

	interface Props {
		box: string;
		name: string;
		/** What the user decides on. */
		environment: Environment;
		onchange: () => void;
		onclose: () => void;
	}
	let { box, name, environment, onchange, onclose }: Props = $props();

	// svelte-ignore state_referenced_locally
	let seen = $state.raw(environment);
	let edits = $state<Edits>({ changed: {}, removed: [], added: [] });
	let confirming = $state(false);
	let problem = $state('');
	let busy = $state(false);
	/** The change that was made: to undo it is to return to revision before. */
	let made = $state.raw<{ before: number; yaml: string; removed: string[]; operation: Polled<Operation> }>();
	let undoing = $state(false);

	const result = $derived(made?.operation.data);
	const failed = $derived(result?.done && result.phase !== 'Succeeded');
	const link = 'text-xs hover:underline disabled:opacity-50';

	$effect(() => made?.operation.start());
	$effect(() => {
		if (result?.done) onchange();
	});

	const message = (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.');

	async function show(variable: string) {
		problem = '';
		try {
			edits.changed[variable] = (await revealVariable(box, name, variable)).value;
		} catch (err) {
			problem = message(err);
		}
	}

	function review(event: SubmitEvent) {
		event.preventDefault();
		problem = problemOf(edits, seen.names);
		confirming = problem === '';
	}

	async function confirm() {
		problem = '';
		busy = true;
		try {
			const { operation } = await setEnvironment(box, name, request(edits), seen.revision);
			made = { before: seen.revision, yaml: toYAML(edits), removed: edits.removed, operation: follow(box, operation) };
			onchange();
		} catch (err) {
			problem = message(err);
			if (err instanceof ApiError && err.code === 'box_changed') {
				try {
					seen = await getEnvironment(box, name);
					const gone = goneFrom(edits, seen.names);
					if (gone.length) problem += ` No longer there, so not in your change: ${gone.join(', ')}.`;
					edits = keepExisting(edits, seen.names);
					if (problemOf(edits, seen.names)) {
						problem += ' ' + problemOf(edits, seen.names);
						confirming = false;
					}
				} catch (again) {
					problem = message(again);
				}
			} else if (err instanceof ApiError && err.code === 'invalid') confirming = false;
		} finally {
			busy = false;
		}
	}
</script>

{#snippet value(id: string, label: string, get: () => string, set: (v: string) => void)}
	<Label.Root for={id} class="sr-only">{label}</Label.Root>
	<textarea {id} rows="1" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="Empty" class="{field} mt-1 [field-sizing:content] max-h-48 font-mono" bind:value={get, set}
	></textarea>
{/snippet}

{#if undoing && made}
	<p class="mb-4 text-sm">Return the Box to revision {made.before}, from before this change?</p>
	<RollbackForm {box} to={made.before} {onchange} {onclose} />
{:else if made}
	<div class="flex flex-col gap-4 text-sm">
		<div role="status">
			{#if !result?.done}
				<p>Changing the environment… You can close this: the change goes on.</p>
			{:else if failed}
				<p class="wrap-anywhere text-red-700 dark:text-red-400">
					The change {result.phase === 'Aborted' ? 'was aborted' : 'failed'}{result.reason ? `: ${result.reason}` : '.'}
				</p>
			{:else}
				<p>The environment is changed.</p>
			{/if}
		</div>
		{#if made.operation.problem && !result?.done}
			<p role="alert" class="text-red-700 dark:text-red-400">{made.operation.problem}</p>
		{/if}
		{#if failed}
			<p>The Box still asks for the new environment, so a later change of the Box tries it again. A rollback ends that.</p>
		{:else if result?.done}
			<div>
				<p>The next apply from Git can replace this. To keep it, change the manifest of Workload {name}:</p>
				{#if made.yaml.includes('- {')}
					<pre class="mt-2 max-h-48 overflow-auto rounded-md bg-stone-100 px-3 py-2 select-all dark:bg-stone-800">{made.yaml}</pre>
				{/if}
				{#if made.removed.length}<p class="mt-2 wrap-anywhere">Remove: {made.removed.join(', ')}</p>{/if}
			</div>
		{/if}
		<div class="flex justify-end gap-3">
			{#if failed}<Button.Root onclick={() => (undoing = true)} class={button}>Roll back…</Button.Root>{/if}
			<Button.Root onclick={onclose} class={button}>Close</Button.Root>
		</div>
	</div>
{:else if confirming}
	<div class="flex flex-col gap-4 text-sm">
		<ul class="list-disc pl-5 wrap-anywhere">
			{#each edits.added as a (a.name)}<li>Add {a.name}{a.value === '' ? ', empty' : ''}</li>{/each}
			{#each Object.entries(edits.changed) as [variable, v] (variable)}<li>Change {variable}{v === '' ? ' to empty' : ''}</li>{/each}
			{#each edits.removed as variable (variable)}<li>Remove {variable}</li>{/each}
		</ul>
		<p class="text-stone-500 dark:text-stone-400">
			This replaces the instances step by step, from revision {seen.revision} of the Box. An instance with a volume stops first, so it is down for a moment.
		</p>
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root onclick={() => { confirming = false; problem = ''; }} disabled={busy} class={button}>Back</Button.Root>
			<Button.Root onclick={confirm} disabled={busy || nothing(edits)} class={button}>Change environment</Button.Root>
		</div>
	</div>
{:else}
	<form onsubmit={review} class="flex flex-col gap-4 text-sm">
		<p class="text-stone-500 dark:text-stone-400">
			Do not put passwords here: every revision of the Box keeps these values. Use <code>kt secret set</code> for them.
		</p>
		<ul class="flex max-h-[50vh] flex-col gap-3 overflow-y-auto p-0.5">
			{#each seen.names as variable (variable)}
				<li>
					<div class="flex flex-wrap items-baseline gap-x-3">
						<code class={['mr-auto wrap-anywhere', edits.removed.includes(variable) && 'line-through opacity-60']}>{variable}</code>
						{#if edits.removed.includes(variable) || variable in edits.changed}
							<Button.Root type="button" class={link} aria-label="Undo {variable}" onclick={() => { edits.removed = edits.removed.filter((n) => n !== variable); delete edits.changed[variable]; }}>Undo</Button.Root>
						{:else}
							<Button.Root type="button" class={link} aria-label="Edit {variable}" onclick={() => show(variable)}>Show and edit</Button.Root>
							<Button.Root type="button" class={link} aria-label="Replace {variable}" onclick={() => (edits.changed[variable] = '')}>Replace</Button.Root>
							<Button.Root type="button" class={link} aria-label="Remove {variable}" onclick={() => edits.removed.push(variable)}>Remove</Button.Root>
						{/if}
					</div>
					{#if variable in edits.changed}
						{@render value(`env-${variable}`, `Value of ${variable}`, () => edits.changed[variable], (v) => (edits.changed[variable] = v))}
					{/if}
				</li>
			{/each}
			{#each edits.added as a, i (a)}
				<li>
					<div class="flex items-center gap-3">
						<Label.Root for="env-new-{i}" class="sr-only">Name of new variable {i + 1}</Label.Root>
						<input id="env-new-{i}" required maxlength="256" placeholder="NEW_NAME" autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={a.name} class="{field} font-mono" />
						<Button.Root type="button" class={link} aria-label="Remove new variable {i + 1}" onclick={() => edits.added.splice(i, 1)}>Remove</Button.Root>
					</div>
					{@render value(`env-new-value-${i}`, `Value of new variable ${i + 1}`, () => a.value, (v) => (a.value = v))}
				</li>
			{/each}
		</ul>
		<div><Button.Root type="button" class={button} onclick={() => edits.added.push({ name: '', value: '' })}>Add variable</Button.Root></div>
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root type="button" onclick={onclose} class={button}>Cancel</Button.Root>
			<Button.Root type="submit" disabled={nothing(edits)} class={button}>Review</Button.Root>
		</div>
	</form>
{/if}
