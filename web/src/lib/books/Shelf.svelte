<script lang="ts">
	import { resolve } from '$app/paths';
	import type { ShelfCard } from '#lib/api/types.js';
	import { coverColour } from '#lib/books/covers.js';
	import Icon from '#lib/ui/Icon.svelte';
	import { count } from '#lib/ui/words.js';
	import Cover from './Cover.svelte';

	let { cards, folderHref }: { cards: ShelfCard[]; folderHref?: (id?: string) => string } = $props();

	// A series looks like a book with the name of the series.
	const entries = $derived(cards.map(({ id, book, series, folder, books }) => ({
		id,
		book: folder || series ? { ...book, title: (folder ?? series)?.name ?? book.title } : book,
		folder,
		series,
		books,
		authors: book.authors.map(({ name }) => name).join(', '),
		firstSeries: book.series[0],
		href: folder
			? folderHref?.(folder.id) ?? resolve('/books') + '?view=folders&folder=' + encodeURIComponent(folder.id)
			: resolve('/') + (series ? 'series/' + encodeURIComponent(series.id) : 'book/' + encodeURIComponent(book.id))
	})));
</script>

<ul role="list">
	{#each entries as { id, book, series, folder, books, authors, firstSeries, href } (id)}
		<li>
			<a {href}>
				<div class={['art', (series || folder) && 'stack']} style:--cover={coverColour(book.cover)}>
					<Cover {book} sizes="(min-width: 37.5em) 10rem, 8rem" />
				</div>
				<strong>{book.title}</strong>
				<span class="line">{authors}</span>
				{#if series || folder}
					<span class="note"><Icon name="layers" /> {count(books, 'book')}</span>
				{:else if firstSeries}
					<span class="line series">{firstSeries.name} {firstSeries.number}</span>
				{/if}
				{#if !series && !folder && book.missing}
					<span class="note"><Icon name="triangle-alert" /> File not found</span>
				{/if}
			</a>
		</li>
	{/each}
</ul>

<style>
	ul {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(6.25rem, 45%), 1fr));
		gap: var(--space-5) var(--space-4);
		margin: 0;
		padding: 0;
		list-style: none;
	}

	li {
		min-width: 0;
	}

	a {
		display: grid;
		gap: var(--space-1);
		min-width: var(--tap-min);
		min-height: var(--tap-min);
		color: var(--text);
		text-decoration: none;
		overflow-wrap: anywhere;
	}

	.art {
		position: relative;
		margin-block: var(--space-2);
		transition: transform var(--dur-fast) var(--ease-standard);
	}

	a:hover .art {
		transform: translateY(calc(-1 * var(--space-1)));
	}

	a:hover strong {
		text-decoration: underline;
	}

	.stack {
		isolation: isolate;
	}

	/* Two more edges behind the cover make it look like a small pile of books. They reach into the space between the cards, so
	   the cover itself is as large as all others. */
	.stack::before, .stack::after {
		content: '';
		position: absolute;
		z-index: -1;
		inset: 0;
		border: 1px solid var(--bg);
		border-radius: var(--radius-cover);
		background: var(--cover, var(--surface-raised));
		transform: translate(var(--space-1), calc(-1 * var(--space-1)));
	}

	.stack::before {
		transform: translate(var(--space-2), calc(-1 * var(--space-2)));
	}

	strong, .line {
		display: -webkit-box;
		-webkit-box-orient: vertical;
		overflow: hidden;
	}

	strong {
		line-height: var(--leading-tight);
		-webkit-line-clamp: 2;
		line-clamp: 2;
	}

	.line {
		-webkit-line-clamp: 1;
		line-clamp: 1;
	}

	.line, .note {
		color: var(--text-muted);
		font-size: var(--text-label);
	}

	.series {
		color: var(--text-faint);
	}

	.note {
		display: flex;
		align-items: flex-start;
		gap: var(--space-1);
	}

	@media (width >= 37.5em) {
		ul {
			grid-template-columns: repeat(auto-fill, minmax(7rem, 1fr));
		}
	}
</style>
