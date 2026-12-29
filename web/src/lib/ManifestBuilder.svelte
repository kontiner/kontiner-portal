<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import {
		addEnv,
		addWorkload,
		nameProblem,
		parse,
		removeEnv,
		removeWorkload,
		renameBox,
		renameWorkload,
		setEnv,
		setField,
		type Field,
		type Model,
		type WorkloadForm
	} from '#lib/builder.ts';
	import { button, field } from '#lib/styles.ts';

	/** The text is the only state: the forms show it, and each change goes into it. */
	let { manifest, onedit, disabled }: { manifest: string; onedit: (manifest: string) => void; disabled: boolean } = $props();

	const parsed = $derived(parse(manifest));
	// While the text is not valid, the forms show what it was before, turned off.
	let last: Model = { workloads: [], others: [], warnings: [] };
	const model = $derived.by(() => (last = parsed.model ?? last));
	let problem = $state.raw<{ key: string; text: string; manifest: string }>();

	const groups: { title: string; inputs: { field: Field; label: string; hint?: string; numeric?: boolean }[] }[] = [
		{
			title: '',
			inputs: [
				{ field: 'image', label: 'Image', hint: 'registry.example/web:1' },
				{ field: 'replicas', label: 'Replicas', numeric: true }
			]
		},
		{
			title: 'Reserved for each replica',
			inputs: [
				{ field: 'cpuRequest', label: 'CPU', hint: '100m' },
				{ field: 'memoryRequest', label: 'Memory', hint: '128Mi' }
			]
		},
		{
			title: 'Limits of each replica',
			inputs: [
				{ field: 'cpuLimit', label: 'CPU', hint: 'No limit' },
				{ field: 'memoryLimit', label: 'Memory', hint: 'As reserved' },
				{ field: 'pids', label: 'Processes', hint: '4096', numeric: true }
			]
		},
		{
			title: 'Ready when this answers',
			inputs: [
				{ field: 'probePath', label: 'Path', hint: '/healthz' },
				{ field: 'probePort', label: 'Port', hint: '8080', numeric: true }
			]
		}
	];

	type Change = Event & { currentTarget: HTMLInputElement };

	/** Renames, or puts the old name back and says why. */
	function rename(e: Change, key: string, old: string, taken: string[], to: (name: string) => string) {
		const name = e.currentTarget.value.trim();
		problem = undefined;
		if (name === old) return;
		const text = nameProblem(name, taken);
		if (text) {
			problem = { key, text, manifest };
			e.currentTarget.value = old;
		} else onedit(to(name));
	}

	const names = (w: WorkloadForm) => [...model.workloads.filter((x) => x !== w).map((x) => x.name), ...model.others.filter((o) => o.startsWith('CronJob ')).map((o) => o.slice(8))];
</script>

<section aria-labelledby="builder" class="flex min-w-0 flex-col gap-4">
	<div class="flex flex-wrap items-center gap-3">
		<h2 id="builder" class="font-medium">Builder</h2>
		<Button.Root type="button" class="{button} ml-auto" disabled={disabled || !!parsed.error} onclick={() => onedit(addWorkload(manifest, model))}>Add workload</Button.Root>
	</div>
	{#if parsed.error !== undefined}
		<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{parsed.error}<br />The builder is off until the YAML is corrected.</p>
	{/if}
	<fieldset disabled={disabled || !!parsed.error} class="flex min-w-0 flex-col gap-4 disabled:opacity-60">
		{#if model.box}
			<div>{@render named('box', 'Box name', model.box.name, (e) => rename(e, 'box', model.box!.name, [], (name) => renameBox(manifest, model, name)))}</div>
		{:else if parsed.model}
			<p class="text-stone-500 dark:text-stone-400">Add a workload to start a new Box, or open a file.</p>
		{/if}
		{#each model.warnings as w (w)}<p class="text-amber-800 dark:text-amber-300">{w}</p>{/each}
		{#each model.workloads as w, n (w.part)}
			<fieldset disabled={!!w.locked} class="flex min-w-0 flex-col gap-4 rounded-lg border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
				<legend class="sr-only">Workload {w.name}</legend>
				<div class="flex items-start gap-3">
					<div class="min-w-0 grow">
						{@render named(`w${n}`, 'Workload name', w.name, (e) => rename(e, `w${n}`, w.name, names(w), (name) => renameWorkload(manifest, model, w, name)))}
					</div>
					<Button.Root type="button" class="{button} mt-6" aria-label="Remove workload {w.name}" onclick={() => onedit(removeWorkload(manifest, model, w))}>Remove</Button.Root>
				</div>
				{#if w.locked}<p class="text-stone-500 dark:text-stone-400">{w.locked}</p>{/if}
				{#each groups as g (g.title)}
					<fieldset class="min-w-0">
						{#if g.title}<legend class="mb-1 font-medium">{g.title}</legend>{/if}
						<div class="grid grid-cols-2 gap-3">
							{#each g.inputs as i (i.field)}
								<div class={{ 'col-span-2': i.field === 'image' }}>
									<Label.Root for="w{n}-{i.field}" class="mb-1 block">{i.label}</Label.Root>
									<input
										id="w{n}-{i.field}"
										value={w.fields[i.field].text}
										disabled={w.fields[i.field].locked}
										placeholder={w.fields[i.field].locked ? 'Only in the YAML' : i.hint}
										inputmode={i.numeric ? 'numeric' : undefined}
										autocomplete="off"
										autocapitalize="none"
										spellcheck="false"
										class={field}
										onchange={(e) => onedit(setField(manifest, w.part, i.field, e.currentTarget.value))}
									/>
								</div>
							{/each}
						</div>
					</fieldset>
				{/each}
				<fieldset class="min-w-0">
					<legend class="mb-1 font-medium">Environment</legend>
					{#if w.envLocked}
						<p class="text-stone-500 dark:text-stone-400">Only the YAML can change it.</p>
					{:else}
						<ul class="flex flex-col gap-2">
							{#each w.env as v, i (i)}
								<li class="flex items-center gap-2">
									<input value={v.name.text} disabled={v.name.locked} aria-label="Name of variable {i + 1}" autocomplete="off" autocapitalize="none" spellcheck="false" class="{field} font-mono" onchange={(e) => onedit(setEnv(manifest, w.part, i, 'name', e.currentTarget.value.trim()))} />
									<input value={v.value.text} disabled={v.value.locked} aria-label="Value of variable {i + 1}" autocomplete="off" autocapitalize="none" spellcheck="false" class="{field} font-mono" onchange={(e) => onedit(setEnv(manifest, w.part, i, 'value', e.currentTarget.value))} />
									<Button.Root type="button" class="text-xs hover:underline disabled:opacity-50" aria-label="Remove variable {v.name.text}" onclick={() => onedit(removeEnv(manifest, w.part, i))}>Remove</Button.Root>
								</li>
							{/each}
						</ul>
						<p class="mt-2 text-stone-500 dark:text-stone-400">Not for passwords: use a Secret.</p>
						<Button.Root type="button" class="{button} mt-2" onclick={() => onedit(addEnv(manifest, w.part))}>Add variable</Button.Root>
					{/if}
				</fieldset>
				{#if w.others.length}
					<p class="wrap-anywhere text-stone-500 dark:text-stone-400">Only in the YAML, and kept: {w.others.join(', ')}.</p>
				{/if}
			</fieldset>
		{/each}
		{#if model.others.length}
			<p class="wrap-anywhere text-stone-500 dark:text-stone-400">Also in the YAML, and kept: {model.others.join(', ')}.</p>
		{/if}
	</fieldset>
</section>

{#snippet named(id: string, label: string, value: string, onchange: (e: Change) => void)}
	<Label.Root for="{id}-name" class="mb-1 block">{label}</Label.Root>
	<input id="{id}-name" {value} {onchange} autocomplete="off" autocapitalize="none" spellcheck="false" class={field} />
	{#if problem?.key === id && problem.manifest === manifest}<p role="alert" class="mt-1 text-red-700 dark:text-red-400">{problem.text}</p>{/if}
{/snippet}
