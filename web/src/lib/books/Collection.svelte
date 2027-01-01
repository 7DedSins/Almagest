<script lang="ts">
	import { resolve } from '$app/paths';
	import { ask } from '#lib/api/client.js';
	import { keepPages, Pages } from '#lib/api/pages.svelte.js';
	import type { BookSummary } from '#lib/api/types.js';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import NotFound from '#lib/ui/NotFound.svelte';
	import { sky } from '#lib/ui/sky.svelte.js';
	import Cover from './Cover.svelte';
	import { coverColour } from './covers.js';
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

	const first = $derived(pages.items[0]);
	const tint = $derived(coverColour(first?.cover ?? null));
	const volume = $derived(kind === 'series' && name ? { id, name } : undefined);
	const cards = $derived(pages.items.map((book) => ({ id: book.id, series: null, folder: null, books: 1, book })));
	const authors = $derived.by(() => {
		const frequency = new Map<string, { id: string; name: string; books: number }>();

		for (const book of pages.items) {
			for (const author of book.authors) {
				const previous = frequency.get(author.id);
				frequency.set(author.id, { ...author, books: (previous?.books ?? 0) + 1 });
			}
		}

		return [...frequency.values()].sort((a, b) => b.books - a.books).slice(0, 3);
	});

	$effect(() => {
		if (kind !== 'series') return;

		sky.tint = tint;
		return () => { sky.tint = undefined; };
	});
</script>

<svelte:head><title>{name ?? (kind === 'author' ? 'Author' : 'Series')} - Almagest</title></svelte:head>

{#if pages.problem?.kind === 'not-found' && !pages.started}
	<NotFound />
{:else}
	{#if kind === 'series'}
		<a class="back" href={resolve('/books')}><Icon name="arrow-left" /> Library</a>
	{:else}
		<div class="author-back"><Button href={resolve('/books')}><Icon name="arrow-left" /> Library</Button></div>
	{/if}
	<header class={[kind === 'series' && first && 'series-head']}>
		{#if kind === 'series' && first}
			<div class="glow" style:--cover-glow={tint}><Cover book={first} sizes="210px" /></div>
		{/if}
		<div>
			{#if kind === 'series'}<p class="overline">Series{pages.ended ? ` \u00b7 ${count(pages.items.length, 'book')}` : ''}</p>{/if}
			<h1>{name ?? (kind === 'author' ? 'Author' : 'Series')}</h1>
			{#if kind === 'series'}
				<div class="authors">
					{#each authors as author (author.id)}
						<a href={resolve('/') + 'author/' + encodeURIComponent(author.id)}>{author.name}</a>
					{/each}
				</div>
			{:else if pages.ended}
				<p>{count(pages.items.length, 'book')}</p>
			{/if}
		</div>
	</header>
	<div class="list">
		<SourceNotice sources={pages.sources} />
		{#if cards.length}
			<Shelf {cards} {volume} />
		{:else if pages.started && !pages.problem}
			<p>There are no books here any more.</p>
		{/if}
		<ListEnd {pages} />
	</div>
{/if}

<style>
	header { margin-block: .75rem 2rem; }
	h1 { color: var(--accent-soft); font-size: clamp(1.8rem, 6.5vw, 3rem); margin: .35rem 0; }
	.series-head { display: grid; gap: 1.25rem; align-items: end; }
	.glow {
		width: min(210px, 60vw);
		box-shadow: 0 0 60px color-mix(in srgb, var(--cover-glow, var(--wash-tint)) var(--cover-halo-strength), transparent);
	}
	.overline { font-size: var(--text-overline); text-transform: uppercase; letter-spacing: .14em; color: var(--text-muted); }
	.authors { display: flex; flex-wrap: wrap; gap: 0 .75rem; }
	.authors a { display: inline-flex; align-items: center; min-height: var(--tap-min); min-width: var(--tap-min); color: var(--link); }

	@media (width >= 37.5em) {
		.series-head { grid-template-columns: minmax(0, 210px) minmax(0, 1fr); }
		.glow { width: 100%; }
	}

	.back {
		display: inline-flex;
		align-items: center;
		gap: .4rem;
		min-height: var(--tap-min);
		color: var(--text-muted);
		text-decoration: none;
	}

	.author-back { margin-bottom: var(--space-4); }

	.list {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-4);
	}

	p {
		margin: 0;
	}
</style>
