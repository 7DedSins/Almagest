<script lang="ts">
	import { getContext } from 'svelte';
	import { resolve } from '$app/paths';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import type { Library, ShelfCard } from '#lib/api/types.js';
	import Constellation from '#lib/books/Constellation.svelte';
	import Orbit from '#lib/books/Orbit.svelte';
	import SeriesRow from '#lib/books/SeriesRow.svelte';
	import FirstSteps from '#lib/library/FirstSteps.svelte';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import { storageWords, worstState } from '#lib/library/runs.js';
	import ScanProgress from '#lib/library/ScanProgress.svelte';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import { count, dateTime } from '#lib/ui/words.js';

	const topShelves = getContext<() => ShelfCard[]>('top shelves');
	const list = $derived(libraries.home?.libraries);
	const books = $derived(list?.reduce((sum, library) => sum + library.books, 0) ?? 0);
	const unread = $derived(list?.reduce((sum, library) => sum + library.unread, 0) ?? 0);
	const sources = $derived(list?.flatMap((library) => library.sources) ?? []);
	const reading = $derived(libraries.home?.continue[0]);
	const hero = $derived(reading?.book ?? libraries.home?.newest[0]);
	const heroBook = $derived(hero ? resolve('/book/[id]', { id: hero.id }) : undefined);
	const heroReader = $derived(reading
		? resolve('/read/[book]/[[edition]]', { book: reading.book.id, edition: reading.editionId ?? undefined })
		: undefined);
	const progress = $derived(reading ? percent(reading.totalProgression) : undefined);
	const remaining = $derived(libraries.home?.continue.slice(1) ?? []);
	const cards = $derived(remaining.map(({ book }) => ({ id: book.id, book, series: null, folder: null, books: 1 })));
	const shelves = $derived((topShelves?.() ?? []).slice(0, 4).flatMap(({ folder }) => folder ? [folder] : []));
	const firstStart = $derived(list?.length === 0);

	function percent(progression: number) {
		return Math.round(Math.min(1, Math.max(0, progression)) * 100);
	}

	function scanState(library: Library): string {
		const state = worstState(library);
		const latest = library.sources.map(({ lastGoodScanAt }) => lastGoodScanAt ?? '').sort().at(-1);
		return state === 'OK' && latest ? 'Last scan ' + dateTime(latest) : storageWords[state];
	}
</script>

<svelte:head><title>{hero ? hero.title + ' - Almagest' : firstStart ? 'Almagest' : 'Your library - Almagest'}</title></svelte:head>

{#if libraries.problem}
	<Notice kind={list ? 'warning' : 'danger'}>
		{explain(libraries.problem)}
		{#snippet action()}
			<Button busy={libraries.busy} onclick={() => libraries.refresh()}>Try again</Button>
		{/snippet}
	</Notice>
{/if}

{#snippet readCount()}
	{#if !live.scan && unread > 0}<p class="muted">{count(books)} of {count(books + unread)} books read</p>{/if}
{/snippet}

{#if list && books > 0}
	<SourceNotice {sources} />
	{#if live.scan}<ScanProgress scan={live.scan} />{/if}
	{@render readCount()}
	{#if hero}
		<section class="hero">
			<Orbit book={hero} {progress} />
			<div class="copy">
				<p class="overline">{reading ? 'You are reading' : 'New in your library'}</p>
				<h1>{hero.title}</h1>
				<p class="muted">{[hero.series[0]?.name, hero.authors.map(({ name }) => name).join(', ')].filter(Boolean).join(' \u00b7 ')}</p>
				{#if progress !== undefined}<p>{progress}% read</p>{/if}
				<div class="action">
					{#if reading}
						<Button kind="primary" href={heroReader}>Go on reading</Button>
						<Button href={heroBook}>About the book</Button>
					{:else}
						<Button kind="primary" href={heroBook}>Open the book</Button>
					{/if}
				</div>
			</div>
		</section>
	{:else}
		<h1>Your library</h1>
	{/if}
	<p class="muted">{count(books, 'book')} in {count(list.length, 'library', 'libraries')}</p>
	{#if cards.length}
		<Constellation title="Continue reading" {cards} editions={remaining.map(({ editionId }) => editionId)} progress={remaining.map(({ totalProgression }) => percent(totalProgression))} />
	{/if}
	<SeriesRow />
	{#each shelves as folder (folder.id)}
		<SeriesRow {folder} />
	{/each}
	{#if list.length > 1}
		<section aria-labelledby="libraries">
			<h2 id="libraries">Libraries</h2>
			<ul role="list">
				{#each list as library (library.id)}
					<li><a class="library" href={resolve('/') + 'library/' + encodeURIComponent(library.id)}>
						<strong>{library.name}</strong>
						<span>{count(library.books, 'book')}</span>
						<span>{scanState(library)}</span>
					</a></li>
				{/each}
			</ul>
		</section>
	{/if}
{:else}
	<h1 class={[firstStart && 'only-heard']}>Your library</h1>
	{#if list}
		<FirstSteps libraries={list} onchange={() => libraries.refresh()} />
		{@render readCount()}
	{:else if !libraries.problem}
		<Loading />
	{/if}
{/if}

<style>
	h1, h2, p { margin: 0; }
	h1 { color: var(--accent-soft); }
	.hero { display: grid; gap: 1.5rem; align-items: center; padding-block: .5rem 2rem; }
	.hero h1 { font-size: clamp(1.9rem, 7vw, 3.25rem); }
	.copy { display: grid; gap: .55rem; }
	.overline { color: var(--text-muted); font-size: var(--text-overline); font-weight: 700; text-transform: uppercase; letter-spacing: .14em; }
	.muted { color: var(--text-muted); }
	.action { display: flex; flex-wrap: wrap; gap: .5rem; margin-top: .7rem; --button-primary-fill: linear-gradient(var(--primary-top), var(--primary-bottom)); --button-primary-shadow: 0 0 34px var(--glow-warm); }
	ul { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(12rem, 100%), 1fr)); gap: .75rem; padding: 0; list-style: none; }
	.library { display: grid; gap: .25rem; min-height: var(--tap-min); padding: 1rem; border: 1px solid var(--border-control); border-radius: 16px; background: var(--surface); color: var(--link); }
	.library span { color: var(--text-muted); }

	@media (width >= 43em) { .hero { grid-template-columns: minmax(0, 300px) minmax(0, 1fr); } }
	@media (width >= 68.75em) { .hero { grid-template-columns: minmax(0, 400px) minmax(0, 1fr); padding-block: 1rem 2.5rem; } }
</style>
