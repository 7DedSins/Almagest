<script lang="ts">
	import { asset } from '$app/paths';
	import { ask } from '#lib/api/client.js';
	import { load } from '#lib/api/loader.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import Card from '#lib/settings/Card.svelte';
	import Page from '#lib/ui/Page.svelte';

	const server = load(async (signal) => session.isOwner ? ask('getServer', {}, signal) : undefined);

	// The build makes server.txt and web.txt. The others are in web/static.
	const licences = [
		{ file: 'server', label: 'The server' },
		{ file: 'web', label: 'The web page' },
		{ file: 'fraunces', label: 'The font Fraunces' },
		{ file: 'dm-sans', label: 'The font DM Sans' },
		{ file: 'lucide', label: 'The icons' },
		{ file: 'foliate-js', label: 'The EPUB engine' },
		{ file: 'literata', label: 'The font Literata' },
		{ file: 'atkinson-hyperlegible', label: 'The font Atkinson Hyperlegible' },
		{ file: 'opendyslexic', label: 'The font OpenDyslexic' }
	];

</script>

<Page title="About">
	{#snippet lead()}See who made Almagest and the work it uses.{/snippet}
	<Card>
		{#if session.isOwner}
			<p>Almagest{server.data?.version === 'dev' ? ', own build' : server.data ? ` ${server.data.version}` : ''}</p>
		{/if}
		<p>Free software under the MIT licence. It contains work of other people:</p>
		<ul class="licence-links" aria-label="Licences">
			{#each licences as { file, label } (file)}
				<!-- asset knows only the files in web/static, so it is told that every name is one of them. -->
				<li><a href={asset(`licences/${file}.txt` as 'licences/lucide.txt')} data-sveltekit-reload>{label}</a></li>
			{/each}
		</ul>
	</Card>
</Page>

<style>
	.licence-links { margin: 0; padding-inline-start: var(--space-5); }
	.licence-links a { display: inline-flex; align-items: center; min-height: var(--tap-min); min-width: var(--tap-min); }
</style>
