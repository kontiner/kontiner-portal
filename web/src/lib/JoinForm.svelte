<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { untrack } from 'svelte';
	import { createJoinToken, type JoinToken, type Node } from '#lib/api.ts';
	import { defaultDataDir, formatLeft, installCommand, joinCommand, joinProblem } from '#lib/join.ts';
	import type { Polled } from '#lib/polled.svelte.ts';
	import { button, field } from '#lib/styles.ts';

	let { nodes, onclose }: { nodes: Polled<Node[]>; onclose: () => void } = $props();

	// The token is only here, so it is gone when the dialog closes.
	let made = $state.raw<JoinToken>();
	let token = $state('');
	let ends = 0;
	let left = $state(0);
	let known = $state.raw<string[]>();

	let server = $state('');
	let dataDir = $state(defaultDataDir);
	let name = $state('');
	let problem = $state('');
	let busy = $state(false);
	let copied = $state('');

	const join = $derived({ server: server.trim(), caSha256: made?.caSha256 ?? '', dataDir: dataDir.trim(), name: name.trim() });
	const wrong = $derived(made ? joinProblem(join) : '');
	const install = $derived(made ? installCommand(join, made.version) : '');
	const joined = $derived(nodes.data?.filter((n) => known && !known.includes(n.name)).map((n) => n.name) ?? []);

	$effect(() => {
		if (!token) return;
		const tick = () => {
			left = Math.max(0, (ends - Date.now()) / 1000);
			if (left === 0) token = '';
		};
		const timer = setInterval(tick, 500);
		return () => clearInterval(timer);
	});

	async function generate() {
		problem = '';
		busy = true;
		try {
			known ??= untrack(() => nodes.data ?? []).map((n) => n.name);
			const t = await createJoinToken();
			ends = Date.now() + t.validSeconds * 1000;
			left = t.validSeconds;
			token = t.token;
			made = { ...t, token: '' };
			server ||= t.server;
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		} finally {
			busy = false;
		}
	}

	async function copy(what: string, text: string) {
		problem = '';
		try {
			await navigator.clipboard.writeText(text);
			copied = what;
			setTimeout(() => (copied = ''), 2000);
		} catch {
			problem = 'The browser did not let the portal copy. Select the text and copy it.';
		}
	}
</script>

{#snippet command(what: string, text: string)}
	<div class="flex items-start gap-2">
		<pre class="min-w-0 grow rounded-md bg-stone-100 px-3 py-2 text-xs wrap-anywhere whitespace-pre-wrap dark:bg-stone-800">{text}</pre>
		<Button.Root onclick={() => copy(what, text)} aria-label="Copy the {what}" class={button}>{copied === what ? 'Copied' : 'Copy'}</Button.Root>
	</div>
{/snippet}

<div class="flex flex-col gap-4 text-sm">
	{#if !made}
		<p>A new node needs Linux with systemd, and a network to the master and the other nodes.</p>
		<p>Generate shows the commands for it and a token. The token lets one computer join the cluster, for 15 minutes.</p>
	{:else}
		<div>
			<Label.Root for="join-server" class="mb-1 block">Master, as the new node reaches it</Label.Root>
			<input id="join-server" bind:value={server} autocomplete="off" autocapitalize="none" spellcheck="false" class={field} />
		</div>
		<div class="grid grid-cols-2 gap-3">
			<div>
				<Label.Root for="join-dir" class="mb-1 block">Data directory</Label.Root>
				<input id="join-dir" bind:value={dataDir} autocomplete="off" autocapitalize="none" spellcheck="false" class={field} />
			</div>
			<div>
				<Label.Root for="join-name" class="mb-1 block">Node name</Label.Root>
				<input id="join-name" bind:value={name} placeholder="The computer's name" autocomplete="off" autocapitalize="none" spellcheck="false" class={field} />
			</div>
		</div>
		{#if wrong}
			<p role="alert" class="text-red-700 dark:text-red-400">{wrong}</p>
		{:else}
			<ol class="flex list-decimal flex-col gap-4 pl-5">
				<li>
					{#if install}
						<p class="mb-2">On the new node, install Kontiner {made.version}, the master's version, and join:</p>
						{@render command('install command', install)}
						<p class="mt-3 mb-2">If <code>kt</code> {made.version} and its worker service are there already, only join, then start the service:</p>
					{:else}
						<p class="mb-2">The master runs {made.version || 'an unknown version'}, which is not a release. Install the same build of <code>kt</code> and its worker service on the new node, join, then start the service:</p>
					{/if}
					{@render command('join command', joinCommand(join))}
					<div class="mt-2">{@render command('start command', 'sudo systemctl enable --now kontiner-worker')}</div>
				</li>
				<li>
					<p class="mb-2">Paste the token when the command asks for it. It is not shown there, and stays out of the shell's history.</p>
					{#if token}
						{@render command('token', token)}
						<p class="mt-1 text-stone-500 dark:text-stone-400">For one node. Expires in <span class="tabular-nums">{formatLeft(left)}</span>.</p>
					{:else}
						<p>The token has expired.</p>
					{/if}
				</li>
				<li>
					<div role="status">
						{#if joined.length}
							<p>Joined: {joined.join(', ')}.</p>
						{:else}
							<p>The node appears here when it has joined.</p>
						{/if}
					</div>
				</li>
			</ol>
		{/if}
		<p class="text-stone-500 dark:text-stone-400">Closing this takes the token off the page. An unused one works until it expires, so do not share it.</p>
	{/if}
	{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
	<div class="flex justify-end gap-3">
		<Button.Root onclick={onclose} class={button}>Close</Button.Root>
		{#if !token}<Button.Root onclick={generate} disabled={busy} class={button}>{made ? 'Generate a new token' : 'Generate'}</Button.Root>{/if}
	</div>
</div>
