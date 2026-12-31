<script lang="ts">
	import { resolve } from '$app/paths';
</script>

<svelte:head>
	<title>Not found - Almagest</title>
</svelte:head>

<h1>There is nothing at this address.</h1>
<p>The link may be old, or the address may have a typing mistake.</p>
<a href={resolve('/')}>Go to the start page</a>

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
