<script lang="ts">
	import type { Snippet } from 'svelte';
	let { children }: { children: Snippet } = $props();
</script>

<div>{@render children()}</div>

<style>
	div {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		padding: var(--space-4) min(1.25rem, 4vw);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-lg);
		background: var(--surface-glass);
		overflow-wrap: anywhere;
	}

	div :global(p), div :global(h2), div :global(h3) { margin: 0; }
	div :global(h2) { font-size: var(--text-heading); }

	/* One line between two rows, and none above the first or below the last. */
	div :global(:is(.set, .row-line):not(:first-child)) { border-top: 1px solid var(--border-subtle); padding-top: var(--space-3); }

	div :global(pre) {
		margin: 0;
		padding: var(--space-3);
		border-radius: var(--radius-md);
		background: var(--surface);
		font-size: var(--text-label);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}

	div :global(select:focus-visible) { outline: 2px solid var(--focus-ring); }
	div :global(select) {
		max-width: 100%;
		min-height: var(--tap-min);
		padding: var(--space-1) var(--space-2);
		color: var(--text);
		background: var(--surface);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-md);
		font: inherit;
	}
</style>
