<script lang="ts">
	import type { Snippet } from 'svelte';

	let { title, children, lead, actions }: {
		title: string;
		children: Snippet;
		lead?: Snippet;
		actions?: Snippet;
	} = $props();
</script>

<svelte:head>
	<title>{title} - Almagest</title>
</svelte:head>

<header>
	<div class="heading">
		<h1>{title}</h1>
		{#if lead}
			<div class="lead">{@render lead()}</div>
		{/if}
	</div>
	{#if actions}
		<div class="actions">{@render actions()}</div>
	{/if}
</header>

{@render children()}

<style>
	header {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-3);
		margin-bottom: var(--space-5);
		overflow-wrap: anywhere;
	}

	.heading {
		flex: 1 1 auto;
		min-width: 0;
	}

	h1 {
		margin: 0;
		color: var(--accent-soft);
		font-family: var(--font-display);
		/* Smaller on a phone, so that a long word such as "Settings" fits at twice the text size too. */
		font-size: clamp(1.75rem, 8vw, var(--text-display));
		font-weight: 500;
		line-height: var(--leading-tight);
		text-wrap: balance;
	}

	.lead {
		margin-top: var(--space-2);
		color: var(--text-muted);
		font-size: var(--text-body);
	}

	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		min-width: 0;
	}
</style>
