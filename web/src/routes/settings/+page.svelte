<script lang="ts">
	import { session } from '#lib/api/session.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import { theme } from '#lib/ui/theme.svelte.js';

	const choices = [
		{ name: 'celestial', label: 'Night sky', hint: 'Dark blue. The normal look.', icon: 'moon' },
		{ name: 'amoled', label: 'Black', hint: 'Saves power on some phones.', icon: 'moon' },
		{ name: 'parchment', label: 'Paper', hint: 'Light.', icon: 'sun' },
		{ name: 'system', label: 'Like my device', hint: 'Light or dark, as your device is set.', icon: 'monitor' }
	] as const;

	let signingOut = $state(false);
	let signOutFailed = $state(false);

	// After it has worked, the frame shows the sign-in in place of this page.
	async function signOut() {
		signingOut = true;
		signOutFailed = false;

		try {
			await session.signOut();
		} catch {
			signOutFailed = true;
		} finally {
			signingOut = false;
		}
	}
</script>

<Page title="Settings">
	<section aria-labelledby="appearance">
		<h2 id="appearance">Appearance</h2>
		<fieldset>
			<legend>Theme</legend>
			{#each choices as { name, label, hint, icon } (name)}
				<label>
					<input type="radio" name="theme" value={name} checked={theme.name === name} onchange={() => theme.choose(name)} />
					<Icon name={icon} />
					<span class="choice"><strong>{label}</strong><span class="muted">{hint}</span></span>
				</label>
			{/each}
		</fieldset>
		<p class="muted">Your choice is kept in this browser only.</p>
	</section>

	<section aria-labelledby="account">
		<h2 id="account">Account</h2>
		{#if session.user}
			<p>Signed in as <strong>{session.user.username}</strong></p>
		{/if}
		<Button busy={signingOut} onclick={signOut}><Icon name="log-out" /> Sign out</Button>
		{#if signOutFailed}
			<Notice kind="danger">You are still signed in, because Almagest did not answer. Try again.</Notice>
		{/if}
	</section>
</Page>

<style>
	section {
		display: grid;
		justify-items: start;
		gap: var(--space-3);
		overflow-wrap: anywhere;
	}

	section + section {
		margin-top: var(--space-6);
	}

	h2, p {
		margin: 0;
	}

	fieldset {
		display: grid;
		gap: var(--space-2);
		width: 100%;
		max-width: 40rem;
		min-width: 0;
		margin: 0;
		padding: 0;
		border: 0;
	}

	legend {
		margin-bottom: var(--space-2);
		padding: 0;
		font-weight: 600;
	}

	label {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-height: var(--tap-min);
		min-width: var(--tap-min);
		padding: var(--space-2) var(--space-3);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-md);
		cursor: pointer;
	}

	label:has(input:checked) {
		background: var(--surface);
	}

	/* The circle is small, so the whole row shows the focus. */
	label:has(input:focus-visible) {
		outline: 2px solid var(--focus-ring);
		outline-offset: var(--space-1);
	}

	input {
		flex: none;
		margin: 0;
		accent-color: var(--accent);
	}

	.choice {
		display: grid;
		min-width: 0;
	}

	.muted {
		color: var(--text-muted);
	}
</style>
