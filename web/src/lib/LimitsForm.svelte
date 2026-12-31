<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { ApiError, getLimits, getRoom, setLimits, type Advice, type Limits, type LimitsDetail, type Operation } from '#lib/api.ts';
	import { changes, formatLimits, formatMost, problem as problemOf, toFields, toLimits, total, warnings, yaml, type Fields } from '#lib/limits.ts';
	import { follow } from '#lib/operation.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import RollbackForm from '#lib/RollbackForm.svelte';
	import { button, field } from '#lib/styles.ts';

	let { box, name, advice, onchange, onclose }: { box: string; name: string; advice?: Advice; onchange: () => void; onclose: () => void } = $props();

	/** What the user decides on. */
	let seen = $state.raw<LimitsDetail>();
	let fields = $state<Fields>();
	/** The user reviews these. */
	let next = $state.raw<Limits>();
	let room = $state<'yes' | 'no' | 'unknown'>();
	let problem = $state('');
	let busy = $state(false);
	/** The change that was made: to undo it is to return to revision before. */
	let made = $state.raw<{ limits: Limits; before: number; operation: Polled<Operation> }>();
	let undoing = $state(false);

	const result = $derived(made?.operation.data);
	const failed = $derived(result?.done && result.phase !== 'Succeeded');
	const message = (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.');

	$effect(() => made?.operation.start());
	$effect(() => {
		if (result?.done) onchange();
	});
	$effect(() => {
		getLimits(box, name)
			.then((l) => {
				seen = l;
				fields = toFields(l);
			})
			.catch((err) => (problem = message(err)));
	});

	const inputs = [
		{ key: 'cpuRequest', label: 'CPU request, in cores', min: 0.001, step: 0.001, required: true },
		{ key: 'cpuLimit', label: 'CPU limit, in cores', min: 0.001, step: 0.001, required: false },
		{ key: 'memoryRequest', label: 'RAM request, in MiB', min: 0, step: 'any', required: true },
		{ key: 'memoryLimit', label: 'RAM limit, in MiB', min: 0, step: 'any', required: false },
		{ key: 'pids', label: 'Process limit', min: 1, step: 1, required: false }
	] as const;

	const different = $derived(seen && fields ? changes(seen, toLimits(fields)).length > 0 : false);

	const all = $derived(seen && next ? changes(seen, next) : []);

	/** Puts the recommendation in the form. It says nothing about processes. */
	function fill() {
		if (advice && fields) fields = { ...toFields(advice), pids: fields.pids };
	}

	async function look(l: Limits) {
		room = undefined;
		const answer = await getRoom(box, name, l).then(
			(a) => a.room,
			() => 'unknown' as const
		);
		if (next === l) room = answer;
	}

	function review(event: SubmitEvent) {
		event.preventDefault();
		if (!fields) return;
		problem = problemOf(fields);
		if (problem) return;
		next = toLimits(fields);
		look(next);
	}

	async function confirm() {
		if (!next || !seen) return;
		problem = '';
		busy = true;
		try {
			const { operation } = await setLimits(box, name, next, seen.revision);
			made = { limits: next, before: seen.revision, operation: follow(box, operation) };
			onchange();
		} catch (err) {
			problem = message(err);
			if (err instanceof ApiError && err.code === 'box_changed') {
				onchange();
				await getLimits(box, name).then((l) => (seen = l), (err) => (problem = message(err)));
			}
		} finally {
			busy = false;
		}
	}
</script>

{#if undoing && made}
	<p class="mb-4 text-sm">Return the Box to revision {made.before}, from before this change?</p>
	<RollbackForm {box} to={made.before} {onchange} {onclose} />
{:else if made}
	<div class="flex flex-col gap-4 text-sm">
		<div role="status">
			{#if !result?.done}
				<p>Changing the limits… You can close this: the change goes on.</p>
			{:else if failed}
				<p class="wrap-anywhere text-red-700 dark:text-red-400">
					The change {result.phase === 'Aborted' ? 'was aborted' : 'failed'}{result.reason ? `: ${result.reason}` : '.'}
				</p>
			{:else}
				<p>The limits are changed.</p>
			{/if}
		</div>
		{#if made.operation.problem && !result?.done}
			<p role="alert" class="text-red-700 dark:text-red-400">{made.operation.problem}</p>
		{/if}
		{#if failed}
			<p>The Box still asks for the new limits, so a later change of the Box tries them again. A rollback ends that.</p>
		{:else if result?.done}
			<div>
				<p>The next apply from Git can replace this. To keep it, set in the manifest of Workload {name}:</p>
				<pre class="mt-2 overflow-x-auto rounded-md bg-stone-100 px-3 py-2 select-all dark:bg-stone-800">{yaml(made.limits)}</pre>
			</div>
		{/if}
		<div class="flex justify-end gap-3">
			{#if failed}<Button.Root onclick={() => (undoing = true)} class={button}>Roll back…</Button.Root>{/if}
			<Button.Root onclick={onclose} class={button}>Close</Button.Root>
		</div>
	</div>
{:else if next && seen}
	<div class="flex flex-col gap-4 text-sm">
		<div>
			<p>For each replica, from revision {seen.revision} of the Box:</p>
			<ul class="mt-1 list-disc pl-5">
				{#each all as c (c.name)}<li>{c.name}: {c.from} to {c.to}</li>{:else}<li>Nothing changes any more</li>{/each}
			</ul>
		</div>
		<div>
			<p>For {seen.replicas === 1 ? 'its 1 replica' : `all ${seen.replicas} replicas`}:</p>
			<ul class="mt-1 list-disc pl-5">{#each total(next, seen.replicas) as t (t)}<li>{t}</li>{/each}</ul>
		</div>
		<ul class="flex flex-col gap-2 text-amber-700 dark:text-amber-400">
			{#if room === 'no'}<li>The nodes do not have room for these requests, so the change will fail.</li>{/if}
			{#each warnings(seen, next) as w (w)}<li>{w}</li>{/each}
		</ul>
		<p class="text-stone-500 dark:text-stone-400">
			{#if room === undefined}Looking for room on the nodes…{:else if room === 'yes'}The nodes seem to have room.{:else if room === 'unknown'}Whether the nodes have room is not known.{/if}
			This replaces the instances step by step.
		</p>
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root onclick={() => { next = undefined; problem = ''; }} disabled={busy} class={button}>Back</Button.Root>
			<Button.Root onclick={confirm} disabled={busy || all.length === 0} class={button}>Change limits</Button.Root>
		</div>
	</div>
{:else if fields && seen}
	<form onsubmit={review} novalidate class="flex flex-col gap-3 text-sm">
		<p class="text-stone-500 dark:text-stone-400">
			For each replica. The request is reserved on a node; the limit is the most that an instance may use.
		</p>
		{#each inputs as i (i.key)}
			<div>
				<Label.Root for={i.key} class="mb-1 block">{i.label}</Label.Root>
				<input id={i.key} type="number" min={i.min} step={i.step} required={i.required} bind:value={fields[i.key]} class={field} />
			</div>
		{/each}
		<p class="text-stone-500 dark:text-stone-400">
			Empty means: no CPU limit, the RAM request as the RAM limit, and 4096 processes.
		</p>
		<dl class="[&_dt]:text-stone-500 dark:[&_dt]:text-stone-400">
			<dt>Most that one instance uses now</dt><dd>{formatMost(seen.used)}</dd>
			<dt class="mt-1">Peak of one instance in 7 days</dt><dd>{formatMost(seen.peak)}</dd>
			{#if advice?.change}<dt class="mt-1">Recommended</dt><dd>{formatLimits(advice)}</dd>{/if}
		</dl>
		{#if advice?.change}
			<div><Button.Root type="button" onclick={fill} class={button}>Fill in what is recommended</Button.Root></div>
		{/if}
		{#if problem}<p role="alert" class="text-red-700 dark:text-red-400">{problem}</p>{/if}
		<div class="flex justify-end gap-3">
			<Button.Root type="button" onclick={onclose} class={button}>Cancel</Button.Root>
			<Button.Root type="submit" disabled={!different} class={button}>Review</Button.Root>
		</div>
	</form>
{:else if problem}
	<p role="alert" class="text-sm text-red-700 dark:text-red-400">{problem}</p>
{:else}
	<p class="text-sm text-stone-500 dark:text-stone-400">Loading…</p>
{/if}
