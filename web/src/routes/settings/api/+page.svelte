<script lang="ts">
	import { onMount } from 'svelte';
	import type { reference as entries } from '#lib/api/reference.js';
	import Card from '#lib/settings/Card.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Chip from '#lib/ui/Chip.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import Tag from '#lib/ui/Tag.svelte';

	type Entry = (typeof entries)[number];
	const groups = ['Library', 'Covers', 'Reading', 'Download', 'Scans and libraries', 'Accounts', 'Sign-in', 'Server', 'E-reader apps'];
	const names: Record<Entry['access'], string> = {
		Look: 'Look', Read: 'Read', Scan: 'Scan', SignedIn: 'Signed in',
		Owner: 'Owner', AppPassword: 'App password', Public: 'Everybody'
	};
	const rights = [
		{ value: '', label: 'Everything' },
		{ value: 'Look', label: 'Look' },
		{ value: 'Read', label: 'Read' },
		{ value: 'Scan', label: 'Scan' }
	];
	let reference = $state.raw<readonly Entry[]>();
	let failed = $state(false);
	let origin = $state('');
	let search = $state('');
	let right = $state('');
	const matches = $derived(reference?.filter((item) => {
		const words = search.toLowerCase().trim().split(/\s+/);
		const text = (item.path + ' ' + item.summary).toLowerCase();
		const allowed = !right || item.access === 'Public' || item.access === right || (right === 'Read' && item.access === 'Look');

		return allowed && words.every((word) => text.includes(word));
	}) ?? []);

	const shown = $derived(groups.map((group) => ({ group, items: matches.filter((item) => item.group === group) })));

	async function readReference() {
		failed = false;

		try {
			reference = (await import('#lib/api/reference.js')).reference;
		} catch {
			failed = true;
		}
	}

	onMount(() => {
		origin = location.origin;
		void readReference();
	});

	function shell(text: string): string {
		return "'" + text.replaceAll("'", "'\"'\"'") + "'";
	}

	function example(item: Entry): string {
		const parts = ['curl', '-X', item.method];

		switch (item.access) {
			case 'Look':
			case 'Read':
			case 'Scan':
				parts.push('-H', shell('Authorization: Bearer alm_key_REPLACE_ME'));
				break;
			case 'Owner':
			case 'SignedIn':
				parts.push('-H', shell('Authorization: Bearer alm_app_REPLACE_ME'));
				break;
			case 'AppPassword':
				parts.push('-u', shell('USERNAME:APP_PASSWORD'));
				break;
		}

		if ('body' in item) {
			parts.push('-H', shell('Content-Type: application/json'), '--data', shell(item.body));
		}

		parts.push(shell(origin + item.path));

		return parts.join(' ');
	}
</script>

<Page title="What the API can do">
	{#snippet lead()}{reference ? 'Programs can use ' + reference.length + ' addresses on this server.' : 'See the addresses programs can use on this server.'}{/snippet}
	{#snippet actions()}<Button href="/api/v1/openapi.yaml">Whole API reference</Button>{/snippet}
	<Card>
		<Field label="Find" name="find" type="search" autocomplete="off" bind:value={search} />
		<fieldset>
			<legend>Show</legend>
			{#each rights as { value, label } (value)}
				<Chip name="right" {value} checked={right === value} onchange={() => (right = value)}>{label}</Chip>
			{/each}
		</fieldset>
		<p class="muted">The word at the end of a line says who may use the address. A key may have Look, Read and Scan. The others need an app that is signed in, the owner, or an app password. Open a line to see an example.</p>
	</Card>
	{#if failed}
		<Notice kind="danger">The API reference could not be opened.
			{#snippet action()}<Button onclick={readReference}>Try again</Button>{/snippet}
		</Notice>
	{:else if !reference}
		<Loading />
	{:else if !matches.length}
		<p>No addresses match.</p>
	{/if}
	{#each shown as { group, items } (group)}
		{#if items.length}
			<Card>
				<h2>{group}</h2>
				{#each items as item (item.method + item.path)}
					<details class="row-line">
						<summary>
							<span class="method">{item.method}</span>
							<code>{item.path}</code>
							<Tag tone={item.access === 'Look' || item.access === 'Read' || item.access === 'Scan' ? 'blue' : 'plain'}>{names[item.access]}</Tag>
							<span class="summary">{item.summary}</span>
							<span class="mark"><Icon name="chevron-right" /></span>
						</summary>
						<pre><code>{example(item)}</code></pre>
					</details>
				{/each}
			</Card>
		{/if}
	{/each}
</Page>

<style>
	fieldset { display: flex; flex-wrap: wrap; gap: var(--space-1); min-width: 0; margin: 0; padding: 0; border: 0; }
	legend { margin-bottom: var(--space-1); padding: 0; font-weight: 600; }
	.muted, .summary, .mark { color: var(--text-muted); }
	.muted { font-size: var(--text-label); }

	summary {
		display: grid;
		grid-template-columns: 3.6rem minmax(0, 1fr) auto 1.25rem;
		align-items: baseline;
		gap: 0.1rem var(--space-2);
		min-height: var(--tap-min);
		cursor: pointer;
		list-style: none;
	}
	summary::-webkit-details-marker { display: none; }
	summary:hover code { color: var(--accent-strong); }
	summary:focus-visible { border-radius: var(--radius-sm); }
	.method { font: 700 var(--text-caption) var(--font-mono); color: var(--link); }
	.summary { grid-column: 2 / -2; font-size: var(--text-label); }
	.mark { grid-area: 1 / 4 / span 2; align-self: center; }
	details[open] .mark { rotate: 90deg; }
	pre { margin-top: var(--space-2); }
</style>
