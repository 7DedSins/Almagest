<script lang="ts">
	import { onMount } from 'svelte';
	import Card from '#lib/settings/Card.svelte';
	import Controls from '#lib/reader/Controls.svelte';
	import { reading } from '#lib/reader/prefs.svelte.js';
	import Page from '#lib/ui/Page.svelte';

	onMount(() => reading.start());
	const prefs = $derived(reading.value);
</script>

<Page title="Reading">
	{#snippet lead()}Choose how the pages of a book look.{/snippet}
	<Card>
		<Controls />
		<p class="sample" data-page-theme={prefs.paper} data-font={prefs.font}
			style:font-size={prefs.size + '%'} style:line-height={prefs.lines || 1.5}>
			The moth keeper took her lantern from the shelf. Beyond the window, the small white wings were already stirring.
		</p>
		<p>Your choice is kept in this browser only.</p>
	</Card>
</Page>

<style>
	@font-face { font-family: Literata; src: url('../../../lib/reader/fonts/literata-latin-wght-normal.woff2') format('woff2'); }
	@font-face { font-family: Atkinson; src: url('../../../lib/reader/fonts/atkinson-hyperlegible-next-latin-wght-normal.woff2') format('woff2'); }
	@font-face { font-family: OpenDyslexic; src: url('../../../lib/reader/fonts/opendyslexic-latin-400-normal.woff2') format('woff2'); }
	.sample { margin: 0; padding: 1rem; border: 1px solid var(--border-control); border-radius: var(--radius-md); background: var(--page-bg); color: var(--page-text); font-family: Georgia, serif; }
	[data-font="literata"] { font-family: Literata, serif; }
	[data-font="atkinson"] { font-family: Atkinson, sans-serif; }
	[data-font="dyslexic"] { font-family: OpenDyslexic, sans-serif; }
</style>
