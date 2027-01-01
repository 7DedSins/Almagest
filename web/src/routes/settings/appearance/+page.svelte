<script lang="ts">
	import Card from '#lib/settings/Card.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Page from '#lib/ui/Page.svelte';
	import { theme } from '#lib/ui/theme.svelte.js';

	const choices = [
		{ name: 'celestial', label: 'Night sky', hint: 'Dark blue. The normal look.', icon: 'moon' },
		{ name: 'amoled', label: 'Black', hint: 'Saves power on some phones.', icon: 'moon' },
		{ name: 'parchment', label: 'Paper', hint: 'Light.', icon: 'sun' },
		{ name: 'system', label: 'Like my device', hint: 'Light or dark, as your device is set.', icon: 'monitor' }
	] as const;
</script>

<Page title="Appearance">
	{#snippet lead()}Choose how Almagest looks.{/snippet}
	<Card>
		<fieldset>
			<legend>Theme</legend>
			{#each choices as { name, label, hint, icon } (name)}
				<label>
					<input type="radio" name="theme" value={name} checked={theme.name === name} onchange={() => theme.choose(name)} />
					{#if name === 'system'}
						<span class="preview dark-system" data-theme="celestial"><Icon name={icon} /></span>
						<span class="preview light-system" data-theme="parchment"><Icon name={icon} /></span>
					{:else}
						<span class="preview" data-theme={name}><Icon name={icon} /></span>
					{/if}
					<span class="choice"><strong>{label}</strong><span class="muted">{hint}</span></span>
				</label>
			{/each}
		</fieldset>
		<p class="muted">Your choice is kept in this browser only.</p>
	</Card>
</Page>

<style>
	.preview {
		display: grid;
		place-items: center;
		flex: none;
		width: 2rem;
		height: 2rem;
		border: 1px solid var(--border-control);
		border-radius: var(--radius-md);
		background: var(--surface);
		color: var(--accent-strong);
	}
	.light-system { display: none; }
	@media (prefers-color-scheme: light) {
		.dark-system { display: none; }
		.light-system { display: grid; }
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
