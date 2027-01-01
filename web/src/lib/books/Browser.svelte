<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import type { PageQuestion } from '#lib/api/pages.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import type { Library, ShelfCard } from '#lib/api/types.js';
	import FirstSteps from '#lib/library/FirstSteps.svelte';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import { count } from '#lib/ui/words.js';
	import ShelfList from './ShelfList.svelte';

	let { library }: { library?: Library } = $props();

	type View = 'folders' | 'series' | 'books';
	type Order = 'title' | 'added';

	const choices = [{ value: 'folders', label: 'Folders' }, { value: 'series', label: 'Series' }, { value: 'books', label: 'Books' }] as const;
	const preferred = readPreference();

	// The last choice in this browser. It counts only when the address says nothing.
	function readPreference(): View {
		try {
			const saved = localStorage.getItem('almagest-view');
			return saved === 'books' || saved === 'series' ? saved : 'folders';
		} catch {
			return 'folders';
		}
	}

	const requestedView = $derived(page.url.searchParams.get('view'));
	const view = $derived<View>(requestedView === 'books' || requestedView === 'series' || requestedView === 'folders' ? requestedView : preferred);
	const folder = $derived(view === 'folders' ? page.url.searchParams.get('folder') ?? undefined : undefined);
	const order = $derived<Order>(page.url.searchParams.get('order') === 'added' ? 'added' : 'title');
	const path = $derived(library ? resolve('/library/[id]', { id: library.id }) : resolve('/books'));
	const list = $derived(library ? [library] : libraries.list);
	const books = $derived(list?.reduce((total, entry) => total + entry.books, 0));

	// The choice stands in the address, so going back and a bookmark both work.
	async function choose(nextView: View, nextOrder: Order, nextFolder?: string) {
		const query = new URLSearchParams();

		if (nextView !== preferred || nextFolder) {
			query.set('view', nextView);
		}

		if (nextOrder === 'added') {
			query.set('order', 'added');
		}

		if (nextFolder) {
			query.set('folder', nextFolder);
		}

		await goto(query.size ? path + '?' + query.toString() : path, { reset: false });
	}

	async function chooseView(next: View) {
		await choose(next, order);

		try {
			localStorage.setItem('almagest-view', next);
		} catch {
			// The choice still works if this browser blocks storage.
		}
	}

	const question: PageQuestion<ShelfCard> = $derived.by(() => {
		// The list keeps this function. Without copies, it would ask for the library that is open later.
		const id = library?.id;
		const sort = order;
		const show = view;
		const inside = folder;

		return async ({ after, limit, signal }) => {
			const query = { library: id, order: sort, after, limit };

			if (show !== 'books') {
				return ask('listShelf', { query: { ...query, view: show, folder: inside } }, signal);
			}

			const result = await ask('listBooks', { query }, signal);

			return { ...result, items: result.items.map((book) => ({ id: book.id, series: null, folder: null, books: 1, book })) };
		};
	});
	function folderHref(id?: string): string {
		const query = new URLSearchParams({ view: 'folders', order });

		if (id) {
			query.set('folder', id);
		}

		return path + '?' + query.toString();
	}

	const address = $derived(path + '?view=' + view + '&order=' + order + (folder ? '&folder=' + encodeURIComponent(folder) : ''));
</script>

<Page title={library?.name ?? 'Library'}>
	{#snippet lead()}
		{#if books !== undefined}{count(books, 'book')}{/if}
	{/snippet}
	{#snippet actions()}
		{#if library && session.isOwner}
			<Button href={resolve('/settings/libraries')}>Manage</Button>
		{/if}
	{/snippet}

	<div class="browser">
		{#if !library && list && list.length > 1}
			<nav class="links libraries" aria-label="Libraries">
				{#each list as entry (entry.id)}
					<a href={resolve('/library/[id]', { id: entry.id })}>{entry.name}</a>
				{/each}
			</nav>
		{/if}

		{#if !library && libraries.problem}
			<Notice kind={list ? 'warning' : 'danger'}>
				{explain(libraries.problem)}
				{#snippet action()}
					<Button busy={libraries.busy} onclick={() => libraries.refresh()}>Try again</Button>
				{/snippet}
			</Notice>
		{/if}

		{#if !library}
			<nav class="links" aria-label="Lists">
				<a href={resolve('/authors')}>Authors</a>
				<a href={resolve('/series')}>Series list</a>
			</nav>
		{/if}

		<div class="choices">
			<fieldset>
				<legend>Show</legend>
				{#each choices as { value, label } (value)}
					<label class="option">
						<input type="radio" name="view" {value} checked={value === view} onchange={() => chooseView(value)} />
						<span>{label}</span>
					</label>
				{/each}
			</fieldset>

			<label class="sort">
				Sort by
				<select value={order} onchange={(event) => choose(view, event.currentTarget.value === 'added' ? 'added' : 'title', folder)}>
					<option value="title">Title</option>
					<option value="added">Newest first</option>
				</select>
			</label>
		</div>

		<ShelfList {address} {question} {folderHref}>
			{#snippet empty()}
				{#if list}
					<FirstSteps libraries={list} onchange={() => libraries.refresh()} />
				{:else if !libraries.problem}
					<Loading />
				{/if}
			{/snippet}
		</ShelfList>
	</div>
</Page>

<style>
	.browser {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-4);
	}

	.links, .choices, .sort {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}

	.links a {
		display: inline-flex;
		align-items: center;
		min-height: var(--tap-min);
		min-width: var(--tap-min);
		max-width: 100%;
		padding: var(--space-1) var(--space-2);
		color: var(--link);
		overflow-wrap: anywhere;
	}

	.choices {
		justify-content: space-between;
	}

	fieldset {
		display: inline-flex;
		max-width: 100%;
		min-width: 0;
		margin: 0;
		padding: 0;
		border: 1px solid var(--border-control);
		border-radius: var(--radius-pill);
		background: var(--surface);
	}

	/* The radios stay in the keyboard order while their labels draw the pill. */
	legend, .option input {
		position: absolute;
		width: 1px;
		height: 1px;
		margin: 0;
		clip-path: inset(50%);
	}

	.option {
		min-width: 0;
		cursor: pointer;
	}

	.option span {
		display: grid;
		place-items: center;
		min-width: var(--tap-min);
		min-height: var(--tap-min);
		/* Less room at the sides on a small phone, so that the word stays in one piece at twice the text size. */
		padding: var(--space-1) min(var(--space-3), 3vw);
		border-radius: var(--radius-pill);
		overflow-wrap: normal;
	}

	.option input:checked + span {
		background: var(--accent);
		color: var(--on-accent);
		text-decoration: underline;
	}

	.option input:focus-visible + span {
		outline: 2px solid var(--focus-ring);
		outline-offset: var(--space-1);
	}

	.sort {
		max-width: 100%;
	}

	select {
		min-width: var(--tap-min);
		min-height: var(--tap-min);
		max-width: 100%;
		padding: var(--space-1) var(--space-2);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-md);
		background: var(--surface);
		color: var(--text);
	}

	@media (width >= 68.75em) {
		.libraries {
			display: none;
		}
	}
</style>
