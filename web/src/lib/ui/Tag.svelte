<script lang="ts">
	import type { Snippet } from 'svelte';

	// A short word with an edge around it, for a right, a date or a state.
	let { tone = 'plain', children }: { tone?: 'plain' | 'blue' | 'good' | 'warning'; children: Snippet } = $props();
</script>

<span class={tone}>{@render children()}</span>

<style>
	span {
		--tone: var(--text-muted);
		display: inline-block;
		padding: 0.15rem 0.6rem;
		border: 1px solid color-mix(in srgb, var(--tone) 45%, transparent);
		border-radius: var(--radius-pill);
		color: var(--tone);
		font-size: var(--text-caption);
		font-weight: 500;
	}

	.blue { --tone: var(--link); }
	.good { --tone: var(--success); }
	.warning { --tone: var(--warning); }
</style>
