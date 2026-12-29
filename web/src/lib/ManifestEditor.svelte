<script lang="ts">
	import { onMount } from 'svelte';
	import { Button, Label } from 'bits-ui';
	import Dialog from '#lib/Dialog.svelte';
	import ManifestBuilder from '#lib/ManifestBuilder.svelte';
	import RollbackForm from '#lib/RollbackForm.svelte';
	import { ApiError, applyManifest, loadManifest, previewManifest, type ManifestPreview, type Operation } from '#lib/api.ts';
	import { describe } from '#lib/history.ts';
	import { follow } from '#lib/operation.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import { mayApply, session } from '#lib/session.svelte.ts';
	import { button, field } from '#lib/styles.ts';

	/** The Box whose manifest is edited, or '' to start from nothing. It does not change. */
	let { from }: { from: string } = $props();

	let manifest = $state('');
	/** What the user decides on, of exactly this text. */
	let seen = $state.raw<{ manifest: string; preview: ManifestPreview }>();
	const preview = $derived(seen?.manifest === manifest ? seen.preview : undefined);
	/** What the text was made from. With `from`, nothing can be edited or applied before it is there. */
	let loaded = $state.raw<{ box: string; revision: number }>();
	let loadProblem = $state('');
	/** The Box is no longer as it was loaded. */
	let outdated = $state(false);
	let problem = $state('');
	let busy = $state(false);
	let made = $state.raw<{ box: string; before: number; operation: Polled<Operation> }>();
	let undoing = $state(false);
	let undone = $state(false);

	/** Every change needs a new preview, also one that brings an earlier text back. */
	function edit(text: string) {
		if (text === manifest) return;
		manifest = text;
		seen = undefined;
	}

	const result = $derived(made?.operation.data);
	const failed = $derived(result?.done && result.phase !== 'Succeeded');
	const removed = $derived(preview?.changes.filter((c) => c.change === 'removed') ?? []);
	const others = $derived(preview?.changes.filter((c) => c.change !== 'removed') ?? []);
	const message = (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.');

	$effect(() => made?.operation.start());

	async function open(event: Event & { currentTarget: HTMLInputElement }) {
		const input = event.currentTarget;
		const file = input.files?.[0];
		if (!file) return;
		problem = '';
		if (file.size > 1 << 20) problem = 'This file is larger than 1 MiB.';
		else edit(await file.text());
		input.value = ''; // the same file can be chosen again
	}

	/** Takes what the Box is now, in place of the text; with `keep`, the text stays if it is still made from that. */
	async function load(keep = false) {
		loadProblem = problem = '';
		busy = true;
		try {
			const { box, revision, manifest: text } = await loadManifest(from);
			if (!keep || revision !== loaded?.revision) edit(text);
			loaded = { box, revision };
			outdated = false;
		} catch (err) {
			// The text stays, but it cannot be applied: see `blocked`.
			loadProblem = message(err);
		} finally {
			busy = false;
		}
	}
	onMount(() => {
		if (from && mayApply(session.user)) load();
	});
	const blocked = $derived(from !== '' && (!loaded || outdated || loadProblem !== ''));

	async function look() {
		const text = manifest;
		try {
			seen = { manifest: text, preview: await previewManifest(text, loaded && { box: loaded.box, revision: loaded.revision }) };
		} catch (err) {
			if (loaded && err instanceof ApiError && err.code === 'box_changed') outdated = true;
			throw err;
		}
	}

	async function act(what: () => Promise<void>) {
		problem = '';
		busy = true;
		try {
			await what();
		} catch (err) {
			problem = message(err);
		} finally {
			busy = false;
		}
	}

	async function apply() {
		if (!preview || blocked) return;
		const { box, revision } = preview;
		try {
			const { operation } = await applyManifest(manifest, preview);
			undone = false;
			made = { box, before: revision, operation: follow(box, operation) };
		} catch (err) {
			seen = undefined;
			// The user decides again on what it would change now.
			if (err instanceof ApiError && (err.code === 'box_changed' || err.code === 'preview_needed')) await look();
			throw err;
		}
	}

	function again() {
		made = undefined;
		seen = undefined;
		// It was recorded, or rolled back since, so the Box is at another revision.
		if (from) load(true);
	}
</script>

<a href="/" class="text-sm text-stone-500 hover:underline dark:text-stone-400">Boxes</a>
<h1 class="mt-1 mb-4 text-xl font-semibold wrap-anywhere">{from ? `Edit Box ${from}` : 'Apply manifest'}</h1>

{#if !mayApply(session.user)}
	<p class="text-sm">Your role may not apply a manifest.</p>
{:else if made}
	<div class="flex max-w-3xl flex-col gap-4 text-sm">
		<div role="status">
			{#if !result?.done}
				<p>Applying to Box {made.box}… You can leave this page: the change goes on.</p>
			{:else if failed}
				<p class="wrap-anywhere text-red-700 dark:text-red-400">
					The change {result.phase === 'Aborted' ? 'was aborted' : 'failed'}{result.reason ? `: ${result.reason}` : '.'}
				</p>
			{:else}
				<p>The manifest is applied to Box {made.box}.</p>
			{/if}
		</div>
		{#if made.operation.problem && !result?.done}
			<p role="alert" class="text-red-700 dark:text-red-400">{made.operation.problem}</p>
		{/if}
		{#if undone}
			<p>A rollback was started. The page of the Box shows its result.</p>
		{:else if failed && made.before > 0}
			<p>The Box still asks for this manifest, so a later change of the Box tries it again. A rollback ends that.</p>
		{:else if failed}
			<p>The Box is new, so there is nothing to roll back to. Correct the manifest and apply it again.</p>
		{/if}
		<div class="flex flex-wrap gap-3">
			{#if failed && made.before > 0 && !undone}<Button.Root onclick={() => (undoing = true)} class={button}>Roll back…</Button.Root>{/if}
			<Button.Root onclick={again} disabled={!result?.done} class={button}>Edit manifest</Button.Root>
			<Button.Root href="/boxes/{made.box}" class={button}>Go to Box {made.box}</Button.Root>
		</div>
	</div>
	<Dialog bind:open={undoing} title="Roll back Box {made.box}">
		<RollbackForm box={made.box} to={made.before} onchange={() => (undone = true)} onclose={() => (undoing = false)} />
	</Dialog>
{:else if from && !loaded}
	{#if loadProblem}
		<div class="flex max-w-3xl flex-col gap-3 text-sm">
			<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">The manifest of Box {from} could not be loaded: {loadProblem}</p>
			<div class="flex flex-wrap gap-3">
				<Button.Root onclick={() => load()} disabled={busy} class={button}>Try again</Button.Root>
				<Button.Root href="/apply" class={button}>Start with an empty manifest</Button.Root>
			</div>
		</div>
	{:else}
		<p role="status" class="text-sm text-stone-500 dark:text-stone-400">Loading the manifest of Box {from}…</p>
	{/if}
{:else}
	{#if loaded}
		<p class="mb-4 max-w-3xl text-sm text-stone-500 dark:text-stone-400">
			Loaded from revision {loaded.revision}, with the values of variables and files; the activity log says that you saw them. Secrets and Configs are only named.
			Comments of the file that was applied are not kept.
		</p>
		{#if loadProblem || outdated}
			<div role="alert" class="mb-4 flex max-w-3xl flex-col gap-3 rounded-md border border-amber-400 p-3 text-sm">
				<p class="wrap-anywhere">
					{loadProblem ? `The Box could not be loaded again: ${loadProblem}` : `Box ${from} changed after it was loaded.`} Your text is still here, but it cannot be
					applied. Copy what you need before you load the Box again.
				</p>
				<div><Button.Root onclick={() => load()} disabled={busy} class={button}>Discard my text and load the Box</Button.Root></div>
			</div>
		{/if}
	{/if}
	<form onsubmit={(e) => { e.preventDefault(); act(look); }} class="flex flex-col gap-4 text-sm">
		<div class="grid gap-6 lg:grid-cols-2">
			<div class="flex min-w-0 flex-col gap-4">
				<div class="flex flex-wrap items-center gap-3">
					<Label.Root for="manifest" class="font-medium">Manifest of one Box, in YAML</Label.Root>
					<input type="file" accept=".yaml,.yml" aria-label="Open a manifest file" onchange={open} disabled={busy} class="ml-auto max-w-full text-xs" />
				</div>
				<textarea
					id="manifest"
					required
					rows="16"
					disabled={busy}
					autocomplete="off"
					autocapitalize="off"
					spellcheck="false"
					class="{field} overflow-x-auto font-mono whitespace-pre lg:sticky lg:top-6 lg:h-[75vh]"
					bind:value={() => manifest, edit}
				></textarea>
			</div>
			<ManifestBuilder {manifest} onedit={edit} disabled={busy} />
		</div>
		<div class="flex flex-wrap items-center gap-3">
			<Button.Root type="submit" disabled={busy || blocked || manifest.trim() === ''} class={button}>Preview</Button.Root>
			<span class="text-stone-500 dark:text-stone-400">A preview changes nothing.</span>
		</div>
		{#if problem}<p role="alert" class="wrap-anywhere whitespace-pre-line text-red-700 dark:text-red-400">{problem}</p>{/if}
	</form>

	{#if preview && !blocked}
		<section aria-labelledby="preview" class="mt-6 flex max-w-3xl flex-col gap-3 text-sm">
			<h2 id="preview" class="font-semibold">
				{preview.revision ? `Box ${preview.box}, from revision ${preview.revision}` : `New Box ${preview.box}`}
			</h2>
			{#if !preview.changed}
				<p>The Box has all of this already. There is nothing to apply.</p>
			{:else}
				{#if removed.length}
					<p class="text-red-700 dark:text-red-400">These are not in the manifest, so they are removed. The data of a volume stays.</p>
					<ul class="list-disc pl-5 wrap-anywhere text-red-700 dark:text-red-400">
						{#each removed as c (c.kind + '/' + c.name)}<li>{describe(c)}</li>{/each}
					</ul>
				{/if}
				{#if others.length}
					<ul class="list-disc pl-5 wrap-anywhere">
						{#each others as c (c.kind + '/' + c.name)}<li>{describe(c)}</li>{/each}
					</ul>
				{:else if !removed.length}
					<p>Only the number of replicas that a scaled workload starts from.</p>
				{/if}
				<p class="text-stone-500 dark:text-stone-400">
					Values are left out, except images and replicas. A changed workload replaces its instances step by step; one with a volume is down for a moment.
				</p>
				<div class="flex flex-wrap gap-3">
					<Button.Root onclick={() => (seen = undefined)} disabled={busy} class={button}>Cancel</Button.Root>
					<Button.Root onclick={() => act(apply)} disabled={busy} class={button}>Apply to Box {preview.box}</Button.Root>
				</div>
			{/if}
		</section>
	{/if}
{/if}
