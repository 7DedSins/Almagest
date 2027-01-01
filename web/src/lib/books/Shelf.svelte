<script lang="ts">
	import type { ShelfCard } from '#lib/api/types.js';
	import Card from './Card.svelte';

	let { cards, folderHref, volume }: {
		cards: ShelfCard[];
		folderHref?: (id?: string) => string;
		volume?: { id: string; name: string };
	} = $props();

	const shelves = $derived(cards.filter(({ folder }) => folder && folder.folders > 0));
	const others = $derived(cards.filter(({ folder }) => !folder || folder.folders === 0));
</script>

{#if shelves.length}
	<ul class="shelves" role="list" aria-label="Shelves">
		{#each shelves as card (card.id)}
			<li><Card {card} {folderHref} wide /></li>
		{/each}
	</ul>
{/if}

{#if others.length}
	<ul role="list">
		{#each others as card (card.id)}
			<li><Card {card} {folderHref} {volume} /></li>
		{/each}
	</ul>
{/if}

<style>
	ul {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(8.625rem, 45%), 1fr));
		gap: 2rem 1.1rem;
		margin: 0;
		padding: .65rem 0 0;
		list-style: none;
	}

	.shelves {
		grid-template-columns: repeat(auto-fill, minmax(min(16.25rem, 100%), 1fr));
		gap: 1rem;
		margin-bottom: 1.25rem;
	}

	li { min-width: 0; }
</style>
