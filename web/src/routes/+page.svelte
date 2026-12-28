<script lang="ts">
	// The small gold line. The type is here so strict TypeScript has a value to check.
	const title: string = 'Almagest';
</script>

<svelte:head>
	<title>{title}</title>
</svelte:head>

<main>
	<p class="overline">{title}</p>
	<h1>The library is not on this page yet.</h1>
	<p class="muted">This page is the placeholder. The catalog comes later.</p>
</main>

<style>
	main {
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
		margin: var(--space-3) 0;
		color: var(--accent-soft);
		font-family: var(--font-display);
		font-size: var(--text-hero);
		font-weight: 500;
		line-height: var(--leading-tight);
	}

	.muted {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-body);
		line-height: var(--leading-normal);
	}
</style>
