<script lang="ts">
	import { resolve } from '$app/paths';
	import { page } from '$app/state';

	const notFound = $derived(page.status === 404);
</script>

<svelte:head>
	<title>{notFound ? 'Not found - Almagest' : 'Error - Almagest'}</title>
</svelte:head>

<main>
	<p class="overline">Almagest</p>
	{#if notFound}
		<h1>There is nothing at this address.</h1>
		<p class="muted">The link may be old, or the address may have a typing mistake.</p>
	{:else}
		<h1>Something went wrong.</h1>
		<p class="muted">Try again in a moment.</p>
	{/if}
	<a href={resolve('/')}>Go to the start page</a>
</main>

<style>
	main {
		box-sizing: border-box;
		min-height: 100vh;
		padding: var(--gutter);
		background: var(--bg-gradient);
	}

	.overline {
		margin: 0;
		color: var(--accent);
		font-size: var(--text-overline);
		letter-spacing: var(--tracking-overline);
		text-transform: uppercase;
	}

	h1 {
		max-width: 60ch;
		margin: var(--space-3) 0;
		color: var(--accent-soft);
		font-family: var(--font-display);
		font-size: var(--text-hero);
		font-weight: 500;
		line-height: var(--leading-tight);
	}

	.muted {
		max-width: 60ch;
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-body);
		line-height: var(--leading-normal);
	}

	a {
		display: inline-flex;
		align-items: center;
		min-height: var(--tap-min);
		margin-top: var(--space-3);
		color: var(--link);
	}

	a:focus-visible {
		outline: 2px solid var(--focus-ring);
		outline-offset: var(--space-1);
	}
</style>
