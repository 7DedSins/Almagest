<script lang="ts">
	import { resolve } from '$app/paths';
	import SeriesRow from '#lib/books/SeriesRow.svelte';
	import { onMount, untrack } from 'svelte';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import type { SearchResult } from '#lib/api/types.js';
	import GroupList from '#lib/books/GroupList.svelte';
	import { Search, search } from '#lib/books/search.svelte.js';
	import Shelf from '#lib/books/Shelf.svelte';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import { count } from '#lib/ui/words.js';

	let field: ReturnType<typeof Field> | undefined = $state();
	// "Show all" counts for one result only. The next words begin with eight again.
	let allAuthors = $state.raw<SearchResult>();
	let allSeries = $state.raw<SearchResult>();
	const result = $derived(search.result);
	const authors = $derived(result && (allAuthors === result ? result.authors : result.authors.slice(0, 8)));
	const series = $derived(result && (allSeries === result ? result.series : result.series.slice(0, 8)));
	const cards = $derived(result?.books.map((book) => ({ id: book.id, book, books: 1, series: null, folder: null })) ?? []);
	// With 50 books in the answer, there are probably more.
	const full = $derived(result && [result.books, result.authors, result.series].some((list) => list.length === Search.limit));
	const nothing = $derived(result && search.found === search.text.trim() &&
		!result.books.length && !result.authors.length && !result.series.length);

	onMount(() => field?.focus());

	$effect(() => {
		const { version } = live;

		if (version > search.version) {
			search.version = version;
			untrack(() => void search.again());
		}
	});

	function submit(event: SubmitEvent) {
		event.preventDefault();
		void search.now();
	}
</script>

<Page title="Search">
	<div class="results">
		<form method="post" onsubmit={submit}>
			<Field
				label="Title, author or series"
				name="search"
				type="search"
				autocomplete="off"
				bind:value={() => search.text, (text) => search.type(text)}
				bind:this={field}
			/>
		</form>
		<!-- Only for screen readers. Everybody else sees the results. -->
		<div class="only-heard" role="status">
			{#if result}
				<!-- With key, two answers with the same numbers are both read aloud. -->
				{#key result}
					<span>{count(result.books.length, 'book')}, {count(result.authors.length, 'author')}, {count(result.series.length, 'series', 'series')}</span>
				{/key}
			{/if}
		</div>
		{#if search.problem}
			<Notice kind={result ? 'warning' : 'danger'}>
				{explain(search.problem)}
				{#snippet action()}
					<Button busy={search.busy} onclick={() => search.now()}>Try again</Button>
				{/snippet}
			</Notice>
		{/if}
		{#if !search.text.trim()}
			<a class="authors" href={resolve('/authors')}>Authors</a>
			<SeriesRow />
		{/if}
		{#if result}
			<SourceNotice sources={result.sources} />
			{#if full}
				<p class="hint">Only the first {Search.limit} are shown. Type more to find the others.</p>
			{/if}
			{#if authors?.length}
				<section aria-labelledby="search-authors">
					<h2 id="search-authors">Authors</h2>
					<GroupList items={authors} />
					{#if authors.length < result.authors.length}
						<div><Button onclick={() => (allAuthors = result)}>Show all</Button></div>
					{/if}
				</section>
			{/if}
			{#if series?.length}
				<section aria-labelledby="search-series">
					<h2 id="search-series">Series</h2>
					<ul class="series" role="list">
						{#each series as item (item.id)}
							<li><a href={resolve('/') + 'series/' + encodeURIComponent(item.id)}>{item.name}</a> <span>{count(item.books, 'book')}</span></li>
						{/each}
					</ul>
					{#if series.length < result.series.length}
						<div><Button onclick={() => (allSeries = result)}>Show all</Button></div>
					{/if}
				</section>
			{/if}
			{#if cards.length}
				<section aria-labelledby="search-books">
					<h2 id="search-books">Books</h2>
					<Shelf {cards} />
				</section>
			{/if}
			{#if nothing}
				<div>
					<p>Nothing found for “{search.found}”.</p>
					<p class="hint">All words must be there. The beginning of a word is enough.</p>
				</div>
			{/if}
		{/if}
	</div>
</Page>

<style>
	.results, section {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		overflow-wrap: anywhere;
	}

	.series { padding: 0; margin: 0; list-style: none; }
	.series a, .authors { display: inline-flex; align-items: center; min-height: var(--tap-min); min-width: var(--tap-min); color: var(--link); }
	.series span { color: var(--text-muted); }

	form {
		max-width: 36rem;
	}

	h2, p {
		margin: 0;
	}

	.hint {
		color: var(--text-muted);
	}
</style>
