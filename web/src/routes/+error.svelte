<script lang="ts">
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import NotFound from '#lib/ui/NotFound.svelte';
</script>

<svelte:head>
	{#if page.status !== 404}
		<title>Error - Almagest</title>
	{/if}
</svelte:head>

{#if page.status === 404}
	<NotFound />
{:else}
	<h1>Something went wrong.</h1>
	<p>Try again in a moment.</p>
	<a href={resolve('/')}>Go to the start page</a>
{/if}

<style>
	h1 {
		margin: 0 0 var(--space-3);
		color: var(--accent-soft);
	}

	p {
		margin: 0;
		color: var(--text-muted);
	}

	a {
		display: inline-flex;
		align-items: center;
		min-height: var(--tap-min);
		margin-top: var(--space-3);
		color: var(--link);
	}
</style>
