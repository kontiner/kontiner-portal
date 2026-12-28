<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { ApiError, getConfigs, revealKey, setConfig, type Config, type ConfigSaved, type Operation } from '#lib/api.ts';
	import { keys, nothing, problemOf, rebase, request, type Edits } from '#lib/environment.ts';
	import KeyEdits from '#lib/KeyEdits.svelte';
	import { follow } from '#lib/operation.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import { button, field } from '#lib/styles.ts';

	interface Props {
		box: string;
		/** What the user decides on; missing to make a new one. */
		config?: Config;
		onchange: () => void;
		onclose: () => void;
	}
	let { box, config, onchange, onclose }: Props = $props();

	const none = { version: '', keys: [], workloads: [] };
	// svelte-ignore state_referenced_locally
	let seen = $state.raw<Pick<Config, 'version' | 'keys' | 'workloads'>>(config ?? none);
	// svelte-ignore state_referenced_locally
	let name = $state(config?.name ?? '');
	// svelte-ignore state_referenced_locally
	let edits = $state<Edits>({ changed: {}, removed: [], added: config ? [] : [{ name: '', value: '' }] });
	/** The values now, of what the user edits, after someone else's change. */
	let current = $state<Record<string, string>>();
	let confirming = $state(false);
	let problem = $state('');
	let busy = $state(false);
	let made = $state.raw<{ saved: ConfigSaved; operation?: Polled<Operation> }>();

	const result = $derived(made?.operation?.data);
	const failed = $derived(result?.done && result.phase !== 'Succeeded');

	$effect(() => made?.operation?.start());

	const message = (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.');

	/** The value of a key at the version that the user decides on. */
	async function valueOf(key: string): Promise<string | undefined> {
		try {
			const { value, version } = await revealKey(box, name, key);
			if (version === seen.version) return value;
			await lookAgain('This Config has changed in the meantime.');
		} catch (err) {
			if (err instanceof ApiError && err.code === 'no_key') await lookAgain(err.message);
			else problem = message(err);
		}
	}

	async function show(key: string) {
		problem = '';
		const value = await valueOf(key);
		if (value !== undefined) edits.changed[key] = value;
	}

	async function showCurrent(key: string) {
		const value = await valueOf(key);
		if (value !== undefined && current) current[key] = value;
	}

	/** Takes the Config as it is now and keeps what the user typed, to be looked at again. */
	async function lookAgain(why: string) {
		confirming = false;
		try {
			const now = (await getConfigs(box)).find((c) => c.name === name);
			seen = now ?? none;
			edits = rebase(edits, seen.keys);
			current = {};
			problem = `${why} ${now ? 'Your edits are kept. Compare them with what the keys are now, then review them again.' : 'It does not exist now. Your edits are kept, and saving them makes it again with only these keys.'}`;
			onchange();
		} catch (err) {
			problem = message(err);
		}
	}

	/** Back to the form after a failed rollout, with what the user typed. */
	async function correct() {
		problem = '';
		try {
			seen = (await getConfigs(box)).find((c) => c.name === name) ?? none;
			edits = rebase(edits, seen.keys);
			current = undefined;
			made = undefined;
			confirming = false;
		} catch (err) {
			problem = message(err);
		}
	}

	function review(event: SubmitEvent) {
		event.preventDefault();
		problem = problemOf(edits, seen.keys, keys);
		confirming = problem === '';
	}

	async function confirm() {
		problem = '';
		busy = true;
		try {
			const saved = await setConfig(box, name, request(edits), seen.version);
			made = { saved, operation: saved.operation ? follow(box, saved.operation) : undefined };
			onchange();
		} catch (err) {
			if (err instanceof ApiError && err.code === 'config_changed') await lookAgain(err.message);
			else {
				problem = message(err);
				if (err instanceof ApiError && err.code === 'invalid') confirming = false;
			}
		} finally {
			busy = false;
		}
	}
</script>

{#if made}
	<div class="flex flex-col gap-4 text-sm">
		<div role="status">
			{#if made.saved.later}
				<p>Config {name} is saved. Another change of this Box is in progress, and the workloads that use the Config restart after it.</p>
			{:else if !made.operation}
				<p>Config {name} is saved. No workload uses it, so nothing restarts.</p>
			{:else if !result?.done}
				<p>Config {name} is saved. Restarting the workloads that use it… You can close this: the change goes on.</p>
			{:else if failed}
				<p class="wrap-anywhere text-red-700 dark:text-red-400">
					Config {name} is saved, but the rollout {result.phase === 'Aborted' ? 'was aborted' : 'failed'}{result.reason ? `: ${result.reason}` : '.'}
				</p>
			{:else}
				<p>Config {name} is saved, and the workloads that use it have restarted.</p>
			{/if}
		</div>
		{#if made.operation?.problem && !result?.done}
			<p role="alert" class="text-red-700 dark:text-red-400">{made.operation.problem}</p>
		{/if}
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		{#if failed}
			<p>To end this, correct the Config. A rollback of the Box does not help: Kontiner uses the Config as it is now for every revision.</p>
		{/if}
		<div class="flex justify-end gap-3">
			{#if failed}<Button.Root onclick={correct} class={button}>Change it again</Button.Root>{/if}
			<Button.Root onclick={onclose} class={button}>Close</Button.Root>
		</div>
	</div>
{:else if confirming}
	<div class="flex flex-col gap-4 text-sm">
		{#if !seen.version}<p class="wrap-anywhere">New Config {name}</p>{/if}
		<ul class="list-disc pl-5 wrap-anywhere">
			{#each edits.added as a (a.name)}<li>Add {a.name}{a.value === '' ? ', empty' : ''}</li>{/each}
			{#each Object.entries(edits.changed) as [key, v] (key)}<li>Change {key}{v === '' ? ' to empty' : ''}</li>{/each}
			{#each edits.removed as key (key)}<li>Remove {key}</li>{/each}
		</ul>
		{#if seen.workloads.length}
			<div>
				<p>Saving restarts the workloads that use it:</p>
				<ul class="list-disc pl-5 wrap-anywhere">{#each seen.workloads as w (w)}<li>{w}</li>{/each}</ul>
			</div>
			<p class="text-stone-500 dark:text-stone-400">
				This replaces the instances step by step. An instance with a volume stops first, so it is down for a moment.
			</p>
		{:else}
			<p>No workload uses it, so nothing restarts.</p>
		{/if}
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root onclick={() => { confirming = false; problem = ''; }} disabled={busy} class={button}>Back</Button.Root>
			<Button.Root onclick={confirm} disabled={busy} class={button}>Save Config</Button.Root>
		</div>
	</div>
{:else}
	<form onsubmit={review} class="flex flex-col gap-4 text-sm">
		<p class="text-stone-500 dark:text-stone-400">
			Do not put passwords here: Kontiner stores these values as plain text. Use <code>kt secret set</code> for them.
		</p>
		{#if !config}
			<div>
				<Label.Root for="config-name" class="font-medium">Name</Label.Root>
				<input
					id="config-name" required maxlength="63" pattern="[a-z0-9]([a-z0-9\-]*[a-z0-9])?" title="Lowercase letters, digits, and -, not starting or ending with -"
					autocomplete="off" autocapitalize="off" spellcheck="false" disabled={seen.version !== ''} bind:value={name} class="{field} mt-1 font-mono"
				/>
			</div>
		{/if}
		<KeyEdits bind:edits names={seen.keys} what={keys.what} example="app.conf" {show} {current} {showCurrent} />
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root type="button" onclick={onclose} class={button}>Cancel</Button.Root>
			<Button.Root type="submit" disabled={nothing(edits)} class={button}>Review</Button.Root>
		</div>
	</form>
{/if}
