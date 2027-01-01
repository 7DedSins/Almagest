<script lang="ts">
	import { resolve } from '$app/paths';
	import { tick } from 'svelte';
	import { session } from '#lib/api/session.svelte.js';
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import { load } from '#lib/api/loader.svelte.js';
	import type { Book, BookState } from '#lib/api/types.js';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import { sky } from '#lib/ui/sky.svelte.js';
	import { coverColour } from './covers.js';
	import { count, date, language, published, role, size } from '#lib/ui/words.js';
	import Cover from './Cover.svelte';
	import Download from './Download.svelte';
	import SeriesForm from './SeriesForm.svelte';

	let { book, onchange }: { book: Book; onchange: (book: Book) => void } = $props();

	let changingState = $state(false);
	let stateProblem = $state.raw<unknown>();
	let editing = $state(false);
	let changeButton: ReturnType<typeof Button> | undefined = $state();
	const library = $derived(libraries.nameOf(book.libraryId));
	const [series] = $derived(book.series);
	const tint = $derived(coverColour(book.cover));

	$effect(() => {
		sky.tint = tint;
		return () => { sky.tint = undefined; };
	});

	const readable = $derived(book.missing ? [] : book.editions.filter(({ format, files }) =>
		(format === 'EPUB' || format === 'KEPUB') &&
		files.length > 0 && ![...files].sort((a, b) => a.position - b.position)[0].missing));
	const files = $derived(book.editions.flatMap(({ format, files }) => files.map((file) => ({ ...file, format }))));

	const bookState = load((signal) => ask('getBookState', { path: { id: book.id } }, signal));
	const places = load((signal) => Promise.all(readable.map(({ id }) => ask('getProgress', { path: { id } }, signal)
		.then((place) => ({ id, place })))));

	function readLabel(id: string): string {
		if (bookState.data?.status === 'FINISHED') return 'Read again';

		const place = places.data?.find((item) => item.id === id)?.place;
		return place?.locator && bookState.data ? 'Go on reading \u00b7 ' + Math.round(place.totalProgression * 100) + ' %' : 'Read';
	}

	async function changeState(status: BookState['status']): Promise<void> {
		changingState = true;
		stateProblem = undefined;
		try {
			bookState.data = await ask('saveBookState', { path: { id: book.id }, body: { status } });
			live.version++;
		} catch (error) {
			stateProblem = error;
		} finally {
			changingState = false;
		}
	}

	// "EPUB, PDF (412 pages)". Only what is known gets a line.
	const facts = $derived([
		['Size', files.length === 1 ? size(files[0].size) : ''],
		['Format', book.editions.map(({ format, pages }) => format + (pages ? ` (${count(pages, 'page')})` : '')).join(', ')],
		['Language', book.language && language(book.language)],
		['Publisher', book.publisher],
		['Published', published(book.published)],
		['Added', date(book.addedAt)],
		...book.people.filter((person) => person.role !== 'author').map((person) => [role(person.role), person.name]),
		['Subjects', book.subjects.join(', ')],
		// The name of an identifier is for example "isbn". A UUID is a random number that only programs need.
		...Object.entries(book.identifiers).filter(([name]) => name !== 'uuid').map(([name, value]) => [name.toUpperCase(), value])
	].filter(([, value]) => value));

	// address('author', 'a/1') gives "/author/a%2F1".
	const address = (kind: string, id: string) => resolve('/') + kind + '/' + encodeURIComponent(id);

	async function done(saved?: Book) {
		editing = false;

		if (saved) {
			onchange(saved);
		}

		// The button is on the page again only after the form has closed.
		await tick();
		changeButton?.focus();
	}
</script>


<svelte:head><title>{book.title} - Almagest</title></svelte:head>

<a class="back" href={series ? address('series', series.id) : address('library', book.libraryId)}>
	<Icon name="arrow-left" /> {series?.name ?? library ?? 'Library'}
</a>
<header>
	<div class="cover" style:--cover-glow={tint}>
		<Cover {book} sizes="(min-width: 68.75em) 210px, 150px" />
	</div>
	<div class="identity">
		{#if series}
			<p class="overline">{series.name}{series.number && ` \u00b7 Book ${series.number}`}</p>
		{/if}
		<h1>{book.title}</h1>
		{#if book.subtitle}<p>{book.subtitle}</p>{/if}
		<div class="authors">
			{#each book.authors as author (author.id)}
				<a href={address('author', author.id)}>{author.name}</a>
			{/each}
		</div>
		<SourceNotice sources={book.sources} />
		{#if book.missing}
			<Notice kind="warning">The last scans found no files for this book. Your reading place is still saved.</Notice>
		{/if}
		{#each readable as edition (edition.id)}
			<div><Button kind="primary" href={resolve('/read/[book]/[[edition]]', { book: book.id, edition: edition.id })}>
				{readLabel(edition.id)}{#if readable.length > 1} ({edition.format}){/if}
			</Button></div>
		{/each}
		<div class="reading-state">
			<div class="state-actions">
				{#if bookState.data?.status === 'READING' || bookState.data?.status === 'UNREAD'}
					<Button busy={changingState} onclick={() => changeState('FINISHED')}>Mark as finished</Button>
					{#if bookState.data.status === 'READING'}
						<Button busy={changingState} onclick={() => changeState('SET_ASIDE')}>Put aside</Button>
					{/if}
				{:else if bookState.data}
					<Button busy={changingState} onclick={() => changeState('UNREAD')}>Mark as not read</Button>
				{/if}
			</div>
			<div class="state-note muted">
				{#if stateProblem || bookState.problem || places.problem}
					<span role="status">{explain(stateProblem ?? bookState.problem ?? places.problem)}</span>
				{:else if bookState.data?.status === 'FINISHED'}
					{bookState.data.finishedAt ? 'You finished this book on ' + date(bookState.data.finishedAt) + '.' : 'You finished this book.'}
				{:else if bookState.data?.status === 'SET_ASIDE'}
					You put this book aside.
				{/if}
			</div>
		</div>
		{#each files as file (file.id)}
			<Download {file} format={file.format} quiet={readable.length > 0} />
		{/each}
	</div>
</header>

<div class="body">
	<dl>
		{#if series}
			<div>
				<dt>Series</dt>
				<dd>
					{#each book.series as { id, name, number } (id)}
						<span><a href={address('series', id)}>{name + (number ? `, book ${number}` : '')}</a></span>
					{/each}
					{#if book.seriesByHand && session.isOwner}<span class="muted">Set by hand</span>{/if}
				</dd>
			</div>
		{/if}
		{#if library}
			<div><dt>Library</dt><dd><a href={address('library', book.libraryId)}>{library}</a></dd></div>
		{/if}
		{#each facts as [name, value], i (i)}
			<div><dt>{name}</dt><dd>{value}</dd></div>
		{/each}
	</dl>

	{#if book.description}
		<p class="description">{book.description}</p>
	{/if}

	<details>
		<summary>Files</summary>
		<ul>
			{#each files as file (file.id)}
				<li>
					{file.format}, {size(file.size)}
					{#if file.missing}<p>The file was not found.</p>{/if}
					{#if file.problem}<p>This file cannot be read. {file.problem}</p>{/if}
					{#if file.path}<p class="muted">Path: {file.path}</p>{/if}
				</li>
			{/each}
		</ul>
	</details>

	{#if editing}
		<SeriesForm {book} ondone={done} />
	{:else if session.isOwner}
		<div><Button bind:this={changeButton} onclick={() => (editing = true)}>Change the series</Button></div>
	{/if}
</div>

<style>
	.state-actions { display: flex; flex-wrap: wrap; gap: .35rem; min-height: var(--tap-min); }
	.state-note { min-height: 1.5em; }

	header, .identity, .body { display: grid; grid-template-columns: minmax(0, 1fr); gap: .75rem; }
	header { gap: 1.25rem; align-items: end; margin-block: .75rem 2rem; }
	.cover {
		width: min(150px, 100%);
		box-shadow: 0 0 60px color-mix(in srgb, var(--cover-glow, var(--wash-tint)) var(--cover-halo-strength), transparent);
	}
	h1, p, dl, dd { margin: 0; }
	h1 { color: var(--accent-soft); font-size: clamp(1.8rem, 6.5vw, 3rem); }
	.overline { font-size: var(--text-overline); text-transform: uppercase; letter-spacing: .14em; justify-self: start; color: var(--text-muted); }
	.authors { display: flex; flex-wrap: wrap; gap: 0 var(--space-3); }
	.description { max-width: 65ch; white-space: pre-line; }
	a { color: var(--link); display: inline-flex; align-items: center; min-width: var(--tap-min); min-height: var(--tap-min); }
	.back { gap: .4rem; color: var(--text-muted); text-decoration: none; }
	dd a { display: inline-block; padding-block: .35rem; align-content: center; }
	dl:not(:empty) {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(10rem, 100%), 1fr));
		border: 1px solid var(--border-subtle);
		border-radius: 16px;
		overflow: hidden;
		background: var(--surface);
		max-width: 54rem;
	}
	dl > div { min-width: 0; padding: .8rem 1rem; border-inline-end: 1px solid var(--border-subtle); border-block-end: 1px solid var(--border-subtle); }
	dt, .muted { color: var(--text-muted); font-size: var(--text-label); }
	dd span { display: block; }
	summary { width: fit-content; min-width: var(--tap-min); min-height: var(--tap-min); padding-block: var(--space-3); cursor: pointer; }
	ul { margin: 0; padding-inline-start: var(--space-5); }

	@media (width >= 37.5em) {
		header { grid-template-columns: minmax(0, 150px) minmax(0, 1fr); }
	}

	@media (width >= 68.75em) {
		header { grid-template-columns: minmax(0, 210px) minmax(0, 1fr); }
		.cover { width: 100%; }
	}
</style>
