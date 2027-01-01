<script lang="ts">
	import { asset, resolve } from '$app/paths';
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { load } from '#lib/api/loader.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import AppPassword from '#lib/settings/AppPassword.svelte';
	import ChangePassword from '#lib/settings/ChangePassword.svelte';
	import DeviceList from '#lib/settings/DeviceList.svelte';
	import ScanToken from '#lib/settings/ScanToken.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Loading from '#lib/ui/Loading.svelte';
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

	const devices = load((signal) => ask('listCredentials', {}, signal));
	// Only the owner may ask. Without an answer, the page just says "Almagest".
	const server = load(async (signal) => session.isOwner ? ask('getServer', {}, signal) : undefined);

	// The build makes server.txt and web.txt. The others are in web/static.
	const licences = [
		{ file: 'server', label: 'The server' },
		{ file: 'web', label: 'The web page' },
		{ file: 'fraunces', label: 'The font Fraunces' },
		{ file: 'dm-sans', label: 'The font DM Sans' },
		{ file: 'lucide', label: 'The icons' }
	];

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

	<section aria-labelledby="password">
		<h2 id="password">Password</h2>
		<ChangePassword />
	</section>

	<section aria-labelledby="devices">
		<h2 id="devices">Your devices</h2>
		{#if devices.problem}
			<Notice kind="danger">
				{explain(devices.problem)}
				{#snippet action()}
					<Button busy={devices.busy} onclick={() => devices.run()}>Try again</Button>
				{/snippet}
			</Notice>
		{:else if !devices.data}
			<Loading />
		{/if}
		{#if devices.data}
			<DeviceList items={devices.data.items} onchange={() => devices.run()} />
		{/if}

		<AppPassword onchange={() => devices.run()} />
		{#if session.isOwner}
			<ScanToken onchange={() => devices.run()} />
		{/if}
	</section>

	{#if session.isOwner}
		<section aria-labelledby="server">
			<h2 id="server">This server</h2>
			<div class="server-links">
				<a href={resolve('/settings/libraries')}>
					<strong>Libraries and scans</strong>
					<span class="muted">Add folders, scan them, and see how the storage is.</span>
				</a>
				<a href={resolve('/settings/readers')}>
					<strong>Readers</strong>
					<span class="muted">Accounts for other people.</span>
				</a>
			</div>
		</section>
	{/if}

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

	<section aria-labelledby="about">
		<h2 id="about">About</h2>
		{#if session.isOwner}
			<p>Almagest{server.data?.version === 'dev' ? ', own build' : server.data ? ` ${server.data.version}` : ''}</p>
		{/if}
		<p>Free software under the MIT licence. It contains work of other people:</p>
		<ul class="licence-links">
			{#each licences as { file, label } (file)}
				<!-- asset knows only the files in web/static, so it is told that every name is one of them. -->
				<li><a href={asset(`licences/${file}.txt` as 'licences/lucide.txt')} data-sveltekit-reload>{label}</a></li>
			{/each}
		</ul>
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

	.licence-links {
		margin: 0;
		padding-inline-start: var(--space-5);
	}

	.licence-links a {
		display: inline-flex;
		align-items: center;
		min-height: var(--tap-min);
		min-width: var(--tap-min);
	}

	.server-links {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		width: 100%;
		max-width: 40rem;
	}

	.server-links a {
		display: grid;
		gap: var(--space-1);
		min-height: var(--tap-min);
		min-width: var(--tap-min);
		padding: var(--space-3);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-md);
		background: var(--surface);
		color: var(--link);
		text-decoration: none;
	}

	.server-links strong {
		text-decoration: underline;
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
