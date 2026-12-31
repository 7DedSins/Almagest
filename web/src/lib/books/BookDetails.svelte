<script lang="ts">
	import { resolve } from '$app/paths';
	import { tick } from 'svelte';
	import { session } from '#lib/api/session.svelte.js';
	import type { Book } from '#lib/api/types.js';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import { count, date, language, published, role, size } from '#lib/ui/words.js';
	import Cover from './Cover.svelte';
	import Download from './Download.svelte';
	import SeriesForm from './SeriesForm.svelte';

	let { book, onchange }: { book: Book; onchange: (book: Book) => void } = $props();

	let editing = $state(false);
	let changeButton: ReturnType<typeof Button> | undefined = $state();
	const library = $derived(libraries.nameOf(book.libraryId));
	const [series] = $derived(book.series);
	const files = $derived(book.editions.flatMap(({ format, files }) => files.map((file) => ({ ...file, format }))));

	// "EPUB, PDF (412 pages)". Only what is known gets a line.
	const facts = $derived([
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

<div class="back">
	{#if series}
		<Button href={address('series', series.id)}><Icon name="arrow-left" /> {series.name}</Button>
	{:else}
		<Button href={address('library', book.libraryId)}><Icon name="arrow-left" /> {library ?? 'Library'}</Button>
	{/if}
</div>
<div class="book">
	<div class="cover">
		<Cover {book} sizes="(min-width: 68.75em) 18rem, (min-width: 37.5em) 15rem, 10rem" />
	</div>
	<div class="details">
		<Page title={book.title}>
			{#snippet lead()}
				{#if book.subtitle}<p>{book.subtitle}</p>{/if}
				<p class="authors">
					{#each book.authors as author (author.id)}
						<a href={address('author', author.id)}>{author.name}</a>
					{/each}
				</p>
			{/snippet}

			<div class="body">
				<SourceNotice sources={book.sources} />
				{#if book.missing}
					<Notice kind="warning">File not found. The last scans did not see any file of this book. The book and your place in it stay.</Notice>
				{/if}
				<!-- This is what most people come for, so it stands above the long text. -->
				{#each files as file (file.id)}
					<Download {file} format={file.format} />
				{/each}
				<Notice>Reading in the browser comes with a later version.</Notice>
				{#if book.description}
					<p class="description">{book.description}</p>
				{/if}

				<dl>
					{#if series}
						<dt>Series</dt>
						<dd>
							{#each book.series as { id, name, number } (id)}
								<span><a href={address('series', id)}>{name}</a>{number && `, book ${number}`}</span>
							{/each}
							{#if book.seriesByHand && session.isOwner}<span class="muted">Set by hand</span>{/if}
						</dd>
					{/if}
					{#if library}
						<dt>Library</dt>
						<dd><a href={address('library', book.libraryId)}>{library}</a></dd>
					{/if}
					{#each facts as [name, value], i (i)}
						<dt>{name}</dt>
						<dd>{value}</dd>
					{/each}
				</dl>

				{#if editing}
					<SeriesForm {book} ondone={done} />
				{:else if session.isOwner}
					<div><Button bind:this={changeButton} onclick={() => (editing = true)}>Change the series</Button></div>
				{/if}

				<details>
					<summary>Files</summary>
					<ul>
						{#each files as file (file.id)}
							<li>
								{file.format}, {size(file.size)}
								{#if file.missing}<p>File not found</p>{/if}
								{#if file.problem}<p>Cannot be read: {file.problem}</p>{/if}
								{#if file.path}<p class="muted">Path: {file.path}</p>{/if}
							</li>
						{/each}
					</ul>
				</details>
			</div>
		</Page>
	</div>
</div>

<style>
	.back {
		margin-bottom: var(--space-4);
	}

	.book, .body {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-4);
	}

	.cover {
		width: min(10rem, 100%);
		justify-self: center;
	}

	p, dl, dd {
		margin: 0;
	}

	.authors {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-3);
		font-size: var(--text-body-lg);
	}

	.description {
		max-width: 65ch;
		/* Line breaks in the text are shown as line breaks. */
		white-space: pre-line;
	}

	a {
		color: var(--link);
	}

	/* The links stand alone in their lines, so they need the room of a finger. */
	.authors a, dd a {
		display: inline-block;
		padding-block: var(--space-2);
	}

	dl {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
	}

	dt {
		margin-top: var(--space-2);
	}

	dt, .muted {
		color: var(--text-muted);
		font-size: var(--text-label);
	}

	dd span {
		display: block;
	}

	summary {
		display: list-item;
		width: fit-content;
		padding-block: var(--space-3);
		cursor: pointer;
	}

	ul {
		display: grid;
		gap: var(--space-2);
		margin: 0;
		padding-inline-start: var(--space-5);
	}

	@media (width >= 37.5em) {
		.book {
			grid-template-columns: 15rem minmax(0, 1fr);
			align-items: start;
			gap: var(--space-6);
		}

		.cover {
			width: 100%;
		}

		dl {
			grid-template-columns: 8rem minmax(0, 1fr);
			align-items: baseline;
			gap: var(--space-2) var(--space-4);
		}

		dt {
			margin-top: 0;
		}
	}

	@media (width >= 68.75em) {
		.book {
			grid-template-columns: 18rem minmax(0, 1fr);
		}
	}
</style>
