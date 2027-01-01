<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { Pages } from '#lib/api/pages.svelte.js';
	import type { ShelfCard } from '#lib/api/types.js';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import ListEnd from './ListEnd.svelte';
	import Shelf from './Shelf.svelte';

	let { pages, empty, folderHref }: {
		pages: Pages<ShelfCard>;
		empty: Snippet;
		folderHref?: (id?: string) => string;
	} = $props();
</script>

<div class="list">
	<SourceNotice sources={pages.sources} />
	{#if pages.items.length}
		<Shelf cards={pages.items} {folderHref} />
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
