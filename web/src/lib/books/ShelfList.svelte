<script lang="ts">
	import type { Snippet } from 'svelte';
	import { keepPages, Pages, type PageQuestion } from '#lib/api/pages.svelte.js';
	import type { ShelfCard } from '#lib/api/types.js';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import ListEnd from './ListEnd.svelte';
	import Shelf from './Shelf.svelte';

	let { address, question, empty }: {
		address: string;
		question: PageQuestion<ShelfCard>;
		empty: Snippet;
	} = $props();

	// The same address gives the same list again, also after a visit to a book.
	const pages = $derived(keepPages(address, () => new Pages(question)));
</script>

<div class="list">
	<SourceNotice sources={pages.sources} />
	{#if pages.items.length}
		<Shelf cards={pages.items} />
	{:else if pages.started && !pages.problem}
		{@render empty()}
	{/if}
	<ListEnd {pages} />
</div>

<style>
	.list {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-4);
	}
</style>
