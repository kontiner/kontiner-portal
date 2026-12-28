<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { runCommand, type CommandResult } from '#lib/api.ts';
	import { needsShell, split } from '#lib/command.ts';
	import { button, field } from '#lib/styles.ts';

	let { box, instance }: { box: string; instance: string } = $props();

	const limits = [
		{ seconds: 30, name: '30 seconds' },
		{ seconds: 60, name: '1 minute' },
		{ seconds: 300, name: '5 minutes' },
		{ seconds: 600, name: '10 minutes' }
	];

	let line = $state('');
	let seconds = $state(30);
	let password = $state('');
	let problem = $state('');
	/** The command that runs now, or ended with this result. */
	let ran = $state.raw<{ line: string; limit: string; result?: CommandResult }>();
	const busy = $derived(ran !== undefined && ran.result === undefined);

	async function run(event: SubmitEvent) {
		event.preventDefault();
		problem = '';
		let command: string[];
		try {
			command = split(line);
		} catch (err) {
			problem = (err as Error).message;
			return;
		}
		if (!command[0]) {
			problem = 'Give a command.';
			return;
		}
		const now = { line, limit: limits.find((l) => l.seconds === seconds)!.name };
		const given = password;
		password = ''; // asked for each time
		ran = now;
		try {
			ran = { ...now, result: await runCommand(box, instance, command, seconds, given) };
		} catch (err) {
			ran = undefined;
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		}
	}
</script>

{#snippet output(title: string, text: string)}
	{#if text}
		<h3 class="mt-3 mb-1 font-medium">{title}</h3>
		<!-- Focusable, so that the keyboard can scroll it. -->
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<pre tabindex="0" role="region" aria-label={title} class="max-h-[50vh] overflow-auto rounded-lg border border-stone-200 bg-white p-3 text-xs dark:border-stone-800 dark:bg-stone-900">{text}</pre>
	{/if}
{/snippet}

<form onsubmit={run} class="flex max-w-3xl flex-col gap-3 text-sm">
	<div>
		<Label.Root for="command" class="font-medium">Command</Label.Root>
		<input id="command" required disabled={busy} placeholder="ls -l /etc" autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={line} class="{field} mt-1 font-mono" />
		{#if needsShell(line)}
			<p class="mt-1 text-stone-500 dark:text-stone-400">No shell reads this command, so |, &gt;, $, and * are plain text. If the image has a shell, use <code>sh -c '…'</code>.</p>
		{/if}
	</div>
	<div class="flex flex-wrap items-end gap-3">
		<div>
			<Label.Root for="command-limit" class="font-medium">Stop it after</Label.Root>
			<select id="command-limit" disabled={busy} bind:value={seconds} class="{field} mt-1">
				{#each limits as l (l.seconds)}<option value={l.seconds}>{l.name}</option>{/each}
			</select>
		</div>
		<div>
			<Label.Root for="command-password" class="font-medium">Your password</Label.Root>
			<input id="command-password" type="password" required disabled={busy} autocomplete="current-password" bind:value={password} class="{field} mt-1" />
		</div>
		<Button.Root type="submit" disabled={busy} class={button}>Run</Button.Root>
	</div>
	<p class="text-stone-500 dark:text-stone-400">
		The command gets no input. The activity log records the program and its exit code, not the arguments or the output.
	</p>
	{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
</form>

{#if ran}
	<div class="mt-4 text-sm">
		<p class="wrap-anywhere"><code>{ran.line}</code></p>
		<div role="status">
			{#if !ran.result}
				<p>Running… Kontiner stops it after {ran.limit}. It goes on when you leave this page, but then you do not see the output.</p>
			{:else if ran.result.timedOut}
				<p class="text-red-700 dark:text-red-400">Stopped after {ran.limit}.</p>
			{:else}
				<p class={{ 'text-red-700 dark:text-red-400': ran.result.exitCode !== 0 }}>Exit code {ran.result.exitCode}</p>
			{/if}
		</div>
		{#if ran.result}
			{#if ran.result.truncated}<p>There was more output than Kontiner returns, so some is missing.</p>{/if}
			{@render output('Output', ran.result.stdout)}
			{@render output('Error output', ran.result.stderr)}
			{#if !ran.result.stdout && !ran.result.stderr}<p class="text-stone-500 dark:text-stone-400">No output.</p>{/if}
		{/if}
	</div>
{/if}
