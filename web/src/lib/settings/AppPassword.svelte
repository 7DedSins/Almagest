<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { ask, Problem } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { session } from '#lib/api/session.svelte.js';
	import type { CreatedCredential } from '#lib/api/types.js';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Secret from '#lib/ui/Secret.svelte';

	// Refresh the device list when a new app password is ready.
	let { onchange }: { onchange: () => void } = $props();

	let name = $state('');
	let field: ReturnType<typeof Field> | undefined = $state();
	let problem = $state.raw<unknown>();
	let busy = $state(false);
	let made = $state.raw<CreatedCredential>();
	const atName = $derived(problem instanceof Problem && problem.kind === 'bad-label');

	let insecure = $state(false);
	let catalogAddress = $state('');
	let copyStatus = $state('');
	let address: HTMLElement | undefined = $state();

	async function copy() {
		try {
			await navigator.clipboard.writeText(catalogAddress);
			copyStatus = 'The catalog address was copied.';
		} catch {
			if (address) {
				getSelection()?.selectAllChildren(address);
			}

			copyStatus = 'The address is selected. Copy it from the page.';
		}
	}

	// Read the address in the browser, where location is available.
	onMount(() => {
		insecure = location.protocol === 'http:';
		catalogAddress = location.origin + '/opds/v1.2/catalog';
	});

	// Make one password and show it until the reader closes the secret.
	async function make(event: SubmitEvent) {
		event.preventDefault();

		if (busy || made) {
			return;
		}

		busy = true;
		problem = undefined;

		try {
			made = await ask('createCredential', { body: { kind: 'app_password', label: name } });
			name = '';
			onchange();
		} catch (error) {
			problem = error;

			if (atName) {
				await tick();
				field?.focus();
			}
		} finally {
			busy = false;
		}
	}

	// Clear the password and return focus to the name field.
	function done() {
		made = undefined;
		field?.focus();
	}
</script>

<h2 id="make-app-password">Use an e-reader app</h2>
<p>Apps such as KOReader can show your library and download books. Each app gets a password of its own. It opens the catalog and nothing else.</p>
{#if insecure}
	<Notice kind="warning">This page has no HTTPS. An app password is sent with every request without protection. Use HTTPS or a VPN.</Notice>
{/if}
<form method="post" onsubmit={make} aria-labelledby="make-app-password">
	<Field label="Name" name="label" autocomplete="off" hint="For example: my e-reader" bind:value={name} bind:this={field} error={atName ? explain(problem) : undefined} required />
	{#if problem && !atName}
		<Notice kind="danger">{explain(problem)}</Notice>
	{/if}
	<div><Button type="submit" busy={busy || !!made}>Make an app password</Button></div>
</form>
{#if catalogAddress}
	<dl>
		<dt>Catalog address</dt>
		<dd bind:this={address}>{catalogAddress}</dd>
		<dt>User name</dt>
		<dd>{session.user?.username}</dd>
	</dl>
	<div><Button onclick={copy}>Copy<span class="only-heard"> catalog address</span></Button></div>
	<div role="status">{copyStatus}</div>
{/if}
{#if made}
	<Secret label={'App password for ' + made.credential.label} secret={made.token} ondone={done} />
{/if}

<style>
	form {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		width: 100%;
		max-width: 28rem;
	}

	h2, p {
		margin: 0;
	}

	p {
		color: var(--text-muted);
	}

	dl, dd {
		margin: 0;
	}

	dt {
		font-weight: 600;
	}

	dd {
		overflow-wrap: anywhere;
		user-select: all;
	}

	dd + dt {
		margin-top: var(--space-2);
	}
</style>
