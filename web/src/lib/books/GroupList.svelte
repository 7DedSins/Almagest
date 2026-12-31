<script lang="ts">
	import { resolve } from '$app/paths';
	import type { Group } from '#lib/api/types.js';
	import { count } from '#lib/ui/words.js';

	let { items, kind }: { items: Group[]; kind: 'author' | 'series' } = $props();
</script>

<ul role="list">
	{#each items as { id, name, books } (id)}
		<li>
			<a href={resolve('/') + kind + '/' + encodeURIComponent(id)}>
				<strong>{name}</strong>
				<span>{count(books, 'book')}</span>
			</a>
		</li>
	{/each}
</ul>

<style>
	ul {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(12rem, 100%), 1fr));
		gap: var(--space-3);
		margin: 0;
		padding: 0;
		list-style: none;
	}

	a {
		display: grid;
		gap: var(--space-1);
		min-height: var(--tap-min);
		min-width: var(--tap-min);
		height: 100%;
		padding: var(--space-2) var(--space-3);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-md);
		color: var(--link);
		text-decoration: none;
		overflow-wrap: anywhere;
	}

	strong {
		text-decoration: underline;
	}

	span {
		color: var(--text-muted);
	}
</style>
