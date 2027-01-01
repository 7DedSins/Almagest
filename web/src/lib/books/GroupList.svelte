<script lang="ts">
	import { resolve } from '$app/paths';
	import type { Group } from '#lib/api/types.js';
	import { count } from '#lib/ui/words.js';
	import { authorLetter } from './names.js';

	let { items, grouped = false }: { items: Group[]; grouped?: boolean } = $props();

	const groups = $derived.by(() => {
		if (!grouped) return new Map([['', items]]);

		const index = new Map<string, Group[]>();

		for (const item of items) {
			const letter = authorLetter(item.name);
			const group = index.get(letter);

			if (group) {
				group.push(item);
			} else {
				index.set(letter, [item]);
			}
		}

		return index;
	});
</script>

{#each groups as [letter, authors] (letter)}
	{#if letter}<h2>{letter}</h2>{/if}
	<ul role="list" aria-label={letter ? 'Authors under ' + letter : undefined}>
		{#each authors as { id, name, books } (id)}
			<li>
				<a href={resolve('/') + 'author/' + encodeURIComponent(id)}>
					<strong>{name}</strong>
					<span>{count(books, 'book')}</span>
				</a>
			</li>
		{/each}
	</ul>
{/each}

<style>
	h2 { margin: 0; color: var(--accent-soft); }
	ul { padding: 0; margin: 0; list-style: none; }
	li + li { border-top: 1px solid var(--border-subtle); }
	a {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		align-items: center;
		gap: .25rem .75rem;
		min-height: var(--tap-min);
		min-width: var(--tap-min);
		padding-block: .35rem;
		color: var(--link);
		overflow-wrap: anywhere;
	}
	span { color: var(--text-muted); }
</style>
