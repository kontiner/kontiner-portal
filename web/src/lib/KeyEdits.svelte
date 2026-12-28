<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import type { Edits } from '#lib/environment.ts';
	import { button, field } from '#lib/styles.ts';

	interface Props {
		edits: Edits;
		/** Those that exist. Their values are hidden until the user asks. */
		names: string[];
		/** What one is called. */
		what: string;
		/** The name of a new one. */
		example: string;
		/** Puts the value of one into edits.changed. */
		show: (name: string) => void;
		/** After someone else's change: what the user asked to see beside their edits. */
		current?: Record<string, string>;
		showCurrent?: (name: string) => void;
	}
	let { edits = $bindable(), names, what, example, show, current, showCurrent }: Props = $props();

	const link = 'text-xs hover:underline disabled:opacity-50';
</script>

{#snippet value(id: string, label: string, get: () => string, set: (v: string) => void)}
	<Label.Root for={id} class="sr-only">{label}</Label.Root>
	<textarea {id} rows="1" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="Empty" class="{field} mt-1 [field-sizing:content] max-h-48 font-mono" bind:value={get, set}
	></textarea>
{/snippet}

<ul class="flex max-h-[50vh] flex-col gap-3 overflow-y-auto p-0.5">
	{#each names as variable (variable)}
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
			{#if current && (variable in edits.changed || edits.removed.includes(variable))}
				{#if variable in current}
					<p class="mt-1 text-xs text-stone-500 dark:text-stone-400">Now:</p>
					<pre class="max-h-48 overflow-auto rounded-md bg-stone-100 px-3 py-2 dark:bg-stone-800">{current[variable] || 'Empty'}</pre>
				{:else}
					<Button.Root type="button" class={link} aria-label="Show what {variable} is now" onclick={() => showCurrent?.(variable)}>Show what it is now</Button.Root>
				{/if}
			{/if}
			{#if variable in edits.changed}
				{@render value(`env-${variable}`, `Value of ${variable}`, () => edits.changed[variable], (v) => (edits.changed[variable] = v))}
			{/if}
		</li>
	{/each}
	{#each edits.added as a, i (a)}
		<li>
			<div class="flex items-center gap-3">
				<Label.Root for="env-new-{i}" class="sr-only">Name of new {what} {i + 1}</Label.Root>
				<input id="env-new-{i}" required maxlength="256" placeholder={example} autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={a.name} class="{field} font-mono" />
				<Button.Root type="button" class={link} aria-label="Remove new {what} {i + 1}" onclick={() => edits.added.splice(i, 1)}>Remove</Button.Root>
			</div>
			{@render value(`env-new-value-${i}`, `Value of new ${what} ${i + 1}`, () => a.value, (v) => (a.value = v))}
		</li>
	{/each}
</ul>
<div><Button.Root type="button" class={button} onclick={() => edits.added.push({ name: '', value: '' })}>Add {what}</Button.Root></div>
