<script lang="ts">
	import { resolve } from '$app/paths';
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import { load } from '#lib/api/loader.svelte.js';
	import type { Library } from '#lib/api/types.js';
	import Shelf from '#lib/books/Shelf.svelte';
	import FirstSteps from '#lib/library/FirstSteps.svelte';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import ScanProgress from '#lib/library/ScanProgress.svelte';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import { count, dateTime } from '#lib/ui/words.js';

	const list = $derived(libraries.list);
	const books = $derived(list?.reduce((sum, library) => sum + library.books, 0) ?? 0);
	const hasBooks = $derived(books > 0);
	const sources = $derived(list?.flatMap((library) => library.sources) ?? []);
	const recent = load(async (signal) => {
		if (hasBooks) {
			return ask('listShelf', { query: { order: 'added', limit: 12 } }, signal);
		}
	});

	function scanState(library: Library): string {
		const states = library.sources.map(({ state }) => state);

		if (states.includes('UNREACHABLE')) {
			return 'Storage does not answer';
		}

		if (states.includes('STALE')) {
			return 'Many files were gone at the last scan';
		}

		if (states.includes('DEGRADED')) {
			return 'Some folders could not be read';
		}

		if (!states.length || states.includes('NEVER_SCANNED')) {
			return 'Not scanned yet';
		}

		const latest = library.sources.reduce((date, source) => {
			const scanned = source.lastGoodScanAt ?? '';

			return scanned > date ? scanned : date;
		}, '');
		const date = dateTime(latest);

		return date ? 'Last scan ' + date : 'Scan complete';
	}

	const cards = $derived(list?.map((library) => ({ ...library, state: scanState(library) })) ?? []);
</script>

<Page title="Your library">
	{#snippet lead()}
		{#if list && hasBooks}
			{count(books, 'book')} in {count(list.length, 'library', 'libraries')}
		{/if}
	{/snippet}

	<div class="home">
		{#if libraries.problem}
			<Notice kind={list ? 'warning' : 'danger'}>
				{explain(libraries.problem)}
				{#snippet action()}
					<Button busy={libraries.busy} onclick={() => libraries.refresh()}>Try again</Button>
				{/snippet}
			</Notice>
		{/if}

		{#if list}
			{#if !hasBooks}
				<FirstSteps libraries={list} onchange={() => libraries.refresh()} />
			{:else}
				<SourceNotice {sources} />
				{#if live.scan}
					<ScanProgress scan={live.scan} />
				{/if}
				<section aria-labelledby="recent">
					<h2 id="recent">Recently added</h2>
					{#if recent.problem}
						<Notice kind={recent.data ? 'warning' : 'danger'}>
							{explain(recent.problem)}
							{#snippet action()}
								<Button busy={recent.busy} onclick={() => recent.run()}>Try again</Button>
							{/snippet}
						</Notice>
					{/if}
					{#if recent.data?.items.length}
						<Shelf cards={recent.data.items} />
					{:else if !recent.problem && (recent.busy || !recent.data)}
						<Loading />
					{/if}
					<a class="see-all" href={resolve('/books') + '?order=added'}>See all, newest first</a>
				</section>

				<section aria-labelledby="libraries">
					<h2 id="libraries">Libraries</h2>
					<ul role="list">
						{#each cards as library (library.id)}
							<li>
								<a class="card" href={resolve('/library/[id]', { id: library.id })}>
									<strong>{library.name}</strong>
									<span>{count(library.books, 'book')}</span>
									<span>{library.state}</span>
								</a>
							</li>
						{/each}
					</ul>
				</section>
			{/if}
		{:else if !libraries.problem}
			<Loading />
		{/if}
	</div>
</Page>

<style>
	.home, section {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-4);
	}

	h2 {
		margin: 0;
	}

	ul {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(12rem, 100%), 1fr));
		gap: var(--space-3);
		margin: 0;
		padding: 0;
		list-style: none;
	}

	.see-all, .card {
		min-width: var(--tap-min);
		min-height: var(--tap-min);
		color: var(--link);
	}

	.see-all {
		display: inline-flex;
		align-items: center;
		justify-self: start;
	}

	.card {
		display: grid;
		gap: var(--space-1);
		height: 100%;
		padding: var(--space-3);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-md);
		background: var(--surface);
		text-decoration: none;
		overflow-wrap: anywhere;
	}

	.card strong {
		text-decoration: underline;
	}

	.card span {
		color: var(--text-muted);
		font-size: var(--text-label);
	}
</style>
