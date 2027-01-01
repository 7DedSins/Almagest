<script lang="ts">
	import { resolve } from '$app/paths';
	import { ask } from '#lib/api/client.js';
	import { keepPages, Pages } from '#lib/api/pages.svelte.js';
	import type { BookSummary } from '#lib/api/types.js';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import NotFound from '#lib/ui/NotFound.svelte';
	import Page from '#lib/ui/Page.svelte';
	import { count } from '#lib/ui/words.js';
	import ListEnd from './ListEnd.svelte';
	import Shelf from './Shelf.svelte';

	// The books of one author or of one series.
	let { kind, id }: { kind: 'author' | 'series'; id: string } = $props();

	const pages = $derived.by(() => {
		// The list keeps this function. Without a copy, it would ask for the series that is open later.
		const query = { [kind]: id };

		return keepPages(kind + ' ' + id, () => new Pages<BookSummary>(({ after, limit, signal }) => ask('listBooks', { query: { ...query, after, limit } }, signal)));
	});

	// The server has no question for one name, but each book has the names of its authors and series.
	const name = $derived.by(() => {
		const [book] = pages.items;

		return (kind === 'author' ? book?.authors : book?.series)?.find((entry) => entry.id === id)?.name;
	});

	// On the page of a series, a card says "Book 2.5" in place of the name that stands above all of them.
	const cards = $derived(pages.items.map((book) => {
		const number = kind === 'series' && book.series.find((entry) => entry.id === id)?.number;
		const series = kind === 'author' ? book.series : number ? [{ id, name: 'Book', number }] : [];

		return { id: book.id, series: null, folder: null, books: 1, book: { ...book, series } };
	}));
</script>

{#if pages.problem?.kind === 'not-found' && !pages.started}
	<NotFound />
{:else}
	<div class="back">
		<Button href={resolve('/books')}><Icon name="arrow-left" /> Library</Button>
	</div>
	<Page title={name ?? (kind === 'author' ? 'Author' : 'Series')}>
		{#snippet lead()}
			{#if pages.ended}{count(pages.items.length, 'book')}{/if}
		{/snippet}
		<div class="list">
			<SourceNotice sources={pages.sources} />
			{#if cards.length}
				<Shelf {cards} />
			{:else if pages.started && !pages.problem}
				<p>There are no books here any more.</p>
			{/if}
			<ListEnd {pages} />
		</div>
	</Page>
{/if}

<style>
	.back {
		margin-bottom: var(--space-4);
	}

	.list {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-4);
	}

	p {
		margin: 0;
	}
</style>
