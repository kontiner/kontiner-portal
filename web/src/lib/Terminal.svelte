<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { onDestroy, tick } from 'svelte';
	import '@xterm/xterm/css/xterm.css';
	import { getSession, terminalAddress, type TerminalState } from '#lib/api.ts';
	import { split } from '#lib/command.ts';
	import { button, field } from '#lib/styles.ts';

	let { box, instance }: { box: string; instance: string } = $props();

	let line = $state('/bin/sh');
	let password = $state('');
	let problem = $state('');
	let phase = $state<'closed' | 'opening' | 'open' | 'ended'>('closed');
	/** How the last one ended. */
	let ending = $state('');
	let screen = $state<HTMLDivElement>();
	let stop = () => {};
	onDestroy(() => stop());

	/** The server takes messages of up to 64 KiB. */
	const maxInput = 32 << 10;
	/** The server waits when 256 KiB of output is not reported as shown. */
	const reportEvery = 32 << 10;

	async function open(event: SubmitEvent) {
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
		const given = password;
		password = ''; // asked for each time
		stop();
		ending = '';
		phase = 'opening';
		let left = false;
		stop = () => (left = true);
		const fail = (message: string) => {
			stop();
			phase = 'closed';
			problem = message;
		};

		let xterm, fitting;
		try {
			// getSession also renews an old session, which a WebSocket cannot.
			[xterm, fitting] = await Promise.all([import('@xterm/xterm'), import('@xterm/addon-fit'), getSession()]);
		} catch (err) {
			if (!left) fail(err instanceof Error ? err.message : 'Something went wrong.');
			return;
		}
		await tick();
		if (left || !screen) return;

		const term = new xterm.Terminal({
			cursorBlink: true,
			fontSize: 13,
			scrollback: 5000,
			// Output comes from the instance, so it opens no pages.
			linkHandler: { activate() {} }
		});
		const fit = new fitting.FitAddon();
		term.loadAddon(fit);
		term.open(screen);
		fit.fit();
		// A terminal takes the Tab key, so the keyboard needs another way out.
		term.attachCustomKeyEventHandler((e) => !(e.key === 'Tab' && e.shiftKey));

		const socket = new WebSocket(terminalAddress(box, instance));
		socket.binaryType = 'arraybuffer';
		const news = (n: object) => socket.readyState === WebSocket.OPEN && socket.send(JSON.stringify(n));
		const input = (bytes: Uint8Array<ArrayBuffer>) => {
			if (phase !== 'open' || socket.readyState !== WebSocket.OPEN) return;
			for (let i = 0; i < bytes.length; i += maxInput) socket.send(bytes.subarray(i, i + maxInput));
		};
		term.onData((s) => input(new TextEncoder().encode(s)));
		term.onBinary((s) => input(Uint8Array.from(s, (c) => c.charCodeAt(0))));
		term.onResize(({ cols, rows }) => phase === 'open' && news({ cols, rows }));
		const sizes = new ResizeObserver(() => fit.fit());
		sizes.observe(screen);
		stop = () => {
			left = true;
			sizes.disconnect();
			socket.close();
			term.dispose();
		};

		const end = (message: string) => {
			ending = message;
			phase = 'ended';
			term.options.disableStdin = true;
			term.options.cursorBlink = false;
		};
		let shown = 0;
		socket.onopen = () => news({ command, password: given, cols: term.cols, rows: term.rows });
		socket.onmessage = ({ data }) => {
			if (left) return;
			if (typeof data !== 'string') {
				term.write(new Uint8Array(data), () => {
					shown += data.byteLength;
					if (shown < reportEvery) return;
					news({ seen: shown });
					shown = 0;
				});
				return;
			}
			const now: TerminalState = JSON.parse(data);
			if (now.open) {
				phase = 'open';
				news({ cols: term.cols, rows: term.rows }); // it may have changed meanwhile
				term.focus();
			} else if (phase === 'opening') {
				fail(now.message ?? 'The terminal did not open.');
			} else {
				end(now.message ?? `The command ended with exit code ${now.exitCode}.`);
			}
		};
		socket.onclose = () => {
			if (left || phase === 'ended') return;
			if (phase === 'opening') fail('The terminal did not open. The instance may be gone, or the portal does not answer.');
			else end('The connection to the portal broke, so the terminal is closed.');
		};
	}

	function close() {
		stop();
		phase = 'closed';
	}
</script>

{#if phase === 'closed' || phase === 'ended'}
	<form onsubmit={open} class="flex max-w-3xl flex-col gap-3 text-sm">
		<div class="flex flex-wrap items-end gap-3">
			<div>
				<Label.Root for="shell" class="font-medium">Shell</Label.Root>
				<input id="shell" required autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={line} class="{field} mt-1 font-mono" />
			</div>
			<div>
				<Label.Root for="shell-password" class="font-medium">Your password</Label.Root>
				<input id="shell-password" type="password" required autocomplete="current-password" bind:value={password} class="{field} mt-1" />
			</div>
			<Button.Root type="submit" class={button}>Open</Button.Root>
		</div>
		<p class="text-stone-500 dark:text-stone-400">
			The image needs a shell. The activity log records who opened it, where, and for how long, not what is typed or shown.
		</p>
		{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
	</form>
{/if}

{#if phase !== 'closed'}
	<div class="mt-3 mb-2 flex flex-wrap items-center gap-3 text-sm">
		<p role="status" class="wrap-anywhere">
			{#if phase === 'opening'}Opening…{:else if phase === 'open'}Open. Leaving this page closes it, and so do 30 minutes without input or output. Shift+Tab leaves the terminal.{:else}{ending}{/if}
		</p>
		<Button.Root type="button" class={button} onclick={close}>{phase === 'ended' ? 'Hide' : 'Close'}</Button.Root>
	</div>
	<div class="rounded-lg bg-black p-2" role="group" aria-label="Terminal">
		<div bind:this={screen} class="h-[60vh] min-h-48 overflow-hidden"></div>
	</div>
{/if}
