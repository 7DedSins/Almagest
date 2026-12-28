<script lang="ts">
	import favicon from '#lib/assets/favicon.svg';
	import type { Snippet } from 'svelte';
	// From src/routes, three levels up is the repo root. This file defines --bg, --accent, and the fonts.
	import '../../../contracts/tokens.css';

	// children is the page drawn inside this shell. For "/" that page is +page.svelte.
	let { children }: { children: Snippet } = $props();
</script>

<svelte:head>
	<link rel="icon" href={favicon} />
</svelte:head>

{@render children()}

<style>
	:global(body) {
		margin: 0;
		background: var(--bg);
		color: var(--text);
		font-family: var(--font-ui);
	}
</style>
