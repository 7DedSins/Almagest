<script lang="ts">
	import type { Snippet } from 'svelte';
	let { name, description, children }: { name: string; description: string; children?: Snippet } = $props();
</script>

<div class="set">
	<div class="words"><strong>{name}</strong><p>{description}</p></div>
	{#if children}<div class="control">{@render children()}</div>{/if}
</div>

<style>
	.set {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		align-items: center;
		gap: var(--space-2) var(--space-4);
	}
	.words { flex: 1 1 14rem; min-width: 0; }
	.control { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); min-width: 0; }
	p { margin: 0; color: var(--text-muted); font-size: var(--text-label); }
</style>
