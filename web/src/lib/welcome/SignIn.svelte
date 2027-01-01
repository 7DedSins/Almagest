<script lang="ts">
	import { tick } from 'svelte';
	import { explain } from '#lib/api/explain.js';
	import { session } from '#lib/api/session.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Notice from '#lib/ui/Notice.svelte';

	let username = $state('');
	let password = $state('');
	let passwordField: ReturnType<typeof Field> | undefined = $state();
	let busy = $state(false);
	let error = $state('');

	async function submit(event: SubmitEvent) {
		event.preventDefault();

		if (busy) {
			return;
		}

		busy = true;
		error = '';

		try {
			await session.signIn(username, password);
		} catch (problem) {
			error = explain(problem);
			password = '';
			// The mistake must be on the page before the focus moves.
			await tick();
			passwordField?.focus();
		} finally {
			busy = false;
		}
	}
</script>

<form method="post" onsubmit={submit}>
	<Field label="User name" name="username" autocomplete="username" bind:value={username} required />
	<Field label="Password" name="password" type="password" autocomplete="current-password" bind:value={password} bind:this={passwordField} required />
	{#if error}
		<Notice kind="danger">{error}</Notice>
	{/if}
	<div><Button kind="primary" type="submit" {busy}>Sign in</Button></div>
</form>

<div class="help">
	<p>Forgot your password? The owner of this server can give you a new one. Are you the owner? Run this on the server:</p>
	<code>docker compose exec almagest /almagest reset-password</code>
</div>

<style>
	form, .help {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		width: 100%;
	}

	form {
		--field-fill: var(--surface-glass);
		--button-primary-fill: linear-gradient(var(--primary-top), var(--primary-bottom));
		--button-primary-shadow: 0 0 34px var(--glow-warm);
	}

	p {
		margin: 0;
	}

	code {
		padding: var(--space-3);
		border-radius: var(--radius-md);
		background: var(--surface-raised);
		overflow-wrap: anywhere;
	}
</style>
