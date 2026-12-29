<script lang="ts">
	import { Button, Label } from 'bits-ui';
	import { saveAlerts, type AlertSettings } from '#lib/api.ts';
	import { button, field } from '#lib/styles.ts';

	let { settings, onsaved, oncancel }: { settings: AlertSettings; onsaved: () => void; oncancel: () => void } = $props();

	// The form starts from the settings as they were when it opened.
	// svelte-ignore state_referenced_locally
	const start = settings;
	let silentMinutes = $state(start.silentMinutes);
	let diskPercent = $state(start.diskPercent);
	let certificateDays = $state(start.certificateDays);
	let readyMinutes = $state(start.readyMinutes);
	let memoryPercent = $state(start.memoryPercent);
	let email = $state(start.mail.host !== '');
	let mail = $state({ ...start.mail });
	let to = $state(start.mail.to.join(', '));
	let password = $state('');
	let useWebhook = $state(start.webhookHost !== '');
	let webhook = $state('');
	let problem = $state('');
	let busy = $state(false);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		problem = '';
		busy = true;
		try {
			await saveAlerts({
				silentMinutes,
				diskPercent,
				certificateDays,
				readyMinutes,
				memoryPercent,
				mail: { ...mail, host: email ? mail.host.trim() : '', from: mail.from.trim(), user: mail.user.trim(), to: to.split(/[\s,]+/).filter(Boolean) },
				password: password === '' ? null : password,
				webhook: !useWebhook ? '' : webhook.trim() === '' ? null : webhook.trim()
			});
			onsaved();
		} catch (err) {
			problem = err instanceof Error ? err.message : 'Something went wrong.';
		} finally {
			busy = false;
		}
	}
</script>

<form onsubmit={submit} class="flex flex-col gap-4 text-sm">
	<div>
		<Label.Root for="silent" class="mb-1 block">A node has not reported for (minutes)</Label.Root>
		<input id="silent" type="number" min="1" max="1440" step="1" required bind:value={silentMinutes} class={field} />
	</div>
	<div>
		<Label.Root for="disk" class="mb-1 block">A node's disk is fuller than (percent)</Label.Root>
		<input id="disk" type="number" min="50" max="99" step="1" required bind:value={diskPercent} class={field} />
		<p class="mt-1 text-stone-500 dark:text-stone-400">It ends at {diskPercent - 2}% or less, so that a disk at the limit does not send message after message.</p>
	</div>
	<div>
		<Label.Root for="ready" class="mb-1 block">A workload has too few ready instances for (minutes)</Label.Root>
		<input id="ready" type="number" min="1" max="1440" step="1" required bind:value={readyMinutes} class={field} />
	</div>
	<div>
		<Label.Root for="memory" class="mb-1 block">An instance uses more of its memory limit than (percent)</Label.Root>
		<input id="memory" type="number" min="50" max="99" step="1" required bind:value={memoryPercent} class={field} />
		<p class="mt-1 text-stone-500 dark:text-stone-400">It ends at {memoryPercent - 5}% or less.</p>
	</div>
	<div>
		<Label.Root for="certificate" class="mb-1 block">The portal's certificate expires within (days)</Label.Root>
		<input id="certificate" type="number" min="1" max="60" step="1" required bind:value={certificateDays} class={field} />
	</div>
	<fieldset class="flex flex-col gap-3">
		<label class="flex items-center gap-2"><input type="checkbox" bind:checked={email} /> Send email</label>
		{#if email}
			<div class="grid grid-cols-3 gap-3">
				<div class="col-span-2">
					<Label.Root for="mail-host" class="mb-1 block">Mail server</Label.Root>
					<input id="mail-host" bind:value={mail.host} required autocapitalize="none" class={field} />
				</div>
				<div>
					<Label.Root for="mail-port" class="mb-1 block">Port</Label.Root>
					<input id="mail-port" type="number" min="1" max="65535" required bind:value={mail.port} class={field} />
				</div>
			</div>
			<div>
				<Label.Root for="mail-security" class="mb-1 block">Connection</Label.Root>
				<select id="mail-security" bind:value={mail.security} class={field}>
					<option value="starttls">STARTTLS (often port 587)</option>
					<option value="tls">TLS (often port 465)</option>
					<option value="none">Not protected, without sign-in</option>
				</select>
			</div>
			{#if mail.security !== 'none'}
				<div>
					<Label.Root for="mail-user" class="mb-1 block">User, if the server needs one</Label.Root>
					<input id="mail-user" bind:value={mail.user} autocomplete="off" autocapitalize="none" class={field} />
				</div>
				<div>
					<Label.Root for="mail-password" class="mb-1 block">Password</Label.Root>
					<input id="mail-password" type="password" bind:value={password} autocomplete="new-password" placeholder={start.hasPassword ? 'Not changed' : ''} class={field} />
				</div>
			{/if}
			<div>
				<Label.Root for="mail-from" class="mb-1 block">From</Label.Root>
				<input id="mail-from" type="email" bind:value={mail.from} required class={field} />
			</div>
			<div>
				<Label.Root for="mail-to" class="mb-1 block">To, with commas between addresses</Label.Root>
				<input id="mail-to" bind:value={to} required autocapitalize="none" class={field} />
			</div>
		{/if}
	</fieldset>
	<fieldset class="flex flex-col gap-3">
		<label class="flex items-center gap-2"><input type="checkbox" bind:checked={useWebhook} /> Send to a webhook</label>
		{#if useWebhook}
			<div>
				<Label.Root for="webhook" class="mb-1 block">Address</Label.Root>
				<input
					id="webhook"
					type="url"
					bind:value={webhook}
					required={start.webhookHost === ''}
					autocomplete="off"
					placeholder={start.webhookHost === '' ? 'https://' : `Not changed (${start.webhookHost})`}
					class={field}
				/>
				<p class="mt-1 text-stone-500 dark:text-stone-400">It gets a POST with JSON. The address is not shown again, as it can hold a key.</p>
			</div>
		{/if}
	</fieldset>
	{#if problem}<p role="alert" class="wrap-anywhere text-red-700 dark:text-red-400">{problem}</p>{/if}
	<div class="flex justify-end gap-3">
		<Button.Root type="button" onclick={oncancel} class={button}>Cancel</Button.Root>
		<Button.Root type="submit" disabled={busy} class={button}>Save</Button.Root>
	</div>
</form>
