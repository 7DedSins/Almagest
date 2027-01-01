<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { resolve } from '$app/paths';
	import { ask, Problem } from '#lib/api/client.js';
	import type { BookState, BookSummary } from '#lib/api/types.js';
	import { explain } from '#lib/api/explain.js';
	import { session } from '#lib/api/session.svelte.js';
	import { copyMessage, CopyFailure } from '#lib/books/copy-message.js';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import { count, dateTime, size } from '#lib/ui/words.js';
	import { reading } from './prefs.svelte.js';
	import { waitForCopy } from './copy.js';
	import { Parts } from './parts.js';
	import { openEpub } from './epub.js';
	import { EpubEngine } from './epub-view.svelte.js';
	import { EditionPlace } from './place.svelte.js';
	import Controls from './Controls.svelte';
	import Contents from './Contents.svelte';
	import Outside from './Outside.svelte';
	import Sheet from './Sheet.svelte';

	let { bookId, editionId }: { bookId: string; editionId?: string } = $props();
	let root = $state<HTMLElement>();
	let area = $state<HTMLDivElement>();
	let engine = $state.raw<EpubEngine>();
	let title = $state('');
	let problem = $state.raw<unknown>();
	let place = $state.raw<EditionPlace>();
	let readingAgain = $state(false);
	let finished = $state(false);
	let stateBusy = $state(false);
	let stateProblem = $state.raw<unknown>();
	let nextBook = $state.raw<BookSummary>();
	let undo: (() => Promise<void>) | undefined;
	let pdf = $state(false);
	let loadingCopy = $state<{ copied: number; total: number }>();
	let sheet = $state<'contents' | 'appearance' | 'outside' | 'end'>();
	let outside = $state('');
	let fade = $state(false);
	let attempt = $state(0);
	let started = $state(false);
	const back = $derived(resolve('/book/[id]', { id: bookId }));
	const percent = $derived(Math.round((engine?.fraction ?? 0) * 100));
	const paused = $derived(!!sheet || !!place?.newer);
	const note = $derived.by(() => {
		if (!engine?.ready || problem) return '';
		if (place?.problem) return explain(place.problem);
		if (stateProblem && sheet !== 'end') return explain(stateProblem);
		if (place?.waiting) return 'Your place is not saved yet. Almagest keeps trying.';
		return readingAgain ? 'You finished this book. You are reading it again.' : '';
	});
	const shown = $derived(!fade || paused || engine?.atStart || !!note);

	onMount(() => {
		reading.start();
		started = true;
	});

	const close = () => { sheet = undefined; };
	const showHeader = () => { fade = false; };

	$effect(() => {
		void attempt;
		if (!started || !area || !root) return;
		const id = bookId;
		const edition = editionId;
		const controller = new AbortController();
		const signal = controller.signal;
		let editionPlace: EditionPlace | undefined;
		let seriesId: string | undefined;
		let restart = false;
		let finishing = false;
		let restarting: Promise<void> | undefined;

		async function changeState(status: BookState['status']): Promise<boolean> {
			try {
				await ask('saveBookState', { path: { id }, body: { status } }, signal);
				return !signal.aborted;
			} catch (error) {
				if (!signal.aborted) stateProblem = error;
				return false;
			}
		}

		async function finish(): Promise<void> {
			sheet = 'end';
			editionPlace?.flush();
			if (finishing || finished) return;

			finishing = true;
			stateBusy = true;
			stateProblem = undefined;
			try {
				await restarting;
				signal.throwIfAborted();
				const marked = await changeState('FINISHED');
				if (signal.aborted) return;

				finished = marked;
				if (finished) restart = false;
			} catch (error) {
				if (!signal.aborted) stateProblem = error;
			} finally {
				finishing = false;
				if (!signal.aborted) stateBusy = false;
			}

			if (!signal.aborted && finished && seriesId && !nextBook) {
				try {
					const book = await following(id, seriesId, signal);
					if (!signal.aborted && finished) nextBook = book;
				} catch (error) {
					if (!signal.aborted && finished) stateProblem = error;
				}
			}
		}

		undo = async () => {
			stateBusy = true;
			stateProblem = undefined;
			if (await changeState('READING')) {
				finished = false;
				close();
			}

			if (!signal.aborted) stateBusy = false;
		};

		const next = new EpubEngine(root, area, signal, {
			showHeader,
			turn: (position, jump) => {
				// After a jump the header stays, because people often look at the contents again.
				fade = !jump;
				readingAgain = false;
				editionPlace?.move(position);
			},
			outside: (address) => { outside = address; sheet = 'outside'; },
			problem: (error) => { problem = error; },
			end: () => { void finish(); }
		});
		engine = next;
		place = undefined;
		readingAgain = false;
		finished = false;
		stateBusy = false;
		stateProblem = undefined;
		nextBook = undefined;
		sheet = undefined;
		problem = undefined;
		pdf = false;
		loadingCopy = undefined;

		void (async () => {
			try {
				const book = await ask('getBook', { path: { id } }, signal);
				signal.throwIfAborted();
				title = book.title;
				seriesId = book.series[0]?.id;
				const selected = edition ? book.editions.find((item) => item.id === edition)
					: book.editions.find(({ format }) => format === 'EPUB' || format === 'KEPUB')
						?? book.editions.find(({ format }) => format === 'PDF');
				if (selected?.format === 'PDF') {
					pdf = true;
					return;
				}
				if (!selected) throw new Problem(edition ? 'not-found' : 'book-unsupported', 404, '');
				if (selected.format !== 'EPUB' && selected.format !== 'KEPUB') throw new Problem('book-unsupported', 422, '');
				const file = [...selected.files].sort((a, b) => a.position - b.position)[0];
				if (!file || file.missing) throw new Problem('file-missing', 404, '');

				editionPlace = new EditionPlace(selected.id, () => {
					if (!restart || finishing || restarting) return;

					stateProblem = undefined;
					restarting = changeState('READING').then((saved) => {
						if (saved) restart = false;
						restarting = undefined;
					});
				});
				place = editionPlace;
				const [position, state] = await Promise.all([
					editionPlace.load(),
					ask('getBookState', { path: { id } }, signal)
				]);
				signal.throwIfAborted();
				restart = state.status === 'FINISHED' && !!position.locator && position.totalProgression >= .98;
				readingAgain = restart;

				await waitForCopy(file.id, {
					signal,
					onprogress: ({ copied }) => { loadingCopy = { copied, total: file.size }; }
				});
				const parts = await Parts.open(file.id, signal);
				const epub = await openEpub(parts);

				if (signal.aborted) {
					epub.destroy();
					return;
				}

				await next.open(epub, title, reading.value, restart ? undefined : position);
				if (!signal.aborted && !next.ready && !problem) throw new Problem('book-broken', 422, '');
			} catch (error) {
				if (!signal.aborted && !problem) problem = error;
			} finally {
				if (!signal.aborted) loadingCopy = undefined;
			}
		})();

		return () => {
			controller.abort();
			editionPlace?.close();
			next.close();
		};
	});

	$effect(() => {
		const prefs = reading.value;
		const open = engine?.ready ? engine : undefined;
		// apply moves the page and reads its number. Without untrack, every page turn would put on the whole appearance again.
		untrack(() => void open?.apply(prefs));
	});

	function key(event: KeyboardEvent): void {
		if (!paused && !problem) engine?.key(event);
	}

	function jump(target: string | number | { fraction: number }): void {
		close();
		void engine?.goTo(target);
	}

	async function following(id: string, series: string, signal: AbortSignal): Promise<BookSummary | undefined> {
		let after: string | undefined;
		let found = false;
		do {
			const page = await ask('listBooks', { query: { series, order: 'series', after } }, signal);
			for (const book of page.items) {
				if (found) return book;
				if (book.id === id) found = true;
			}

			after = page.next ?? undefined;
		} while (after);
	}

	function choose(choice: 'theirs' | 'mine'): void {
		const there = place?.choose(choice, choice === 'mine' ? engine?.place() : undefined);
		if (there) {
			close();
			void engine?.restore(there);
		}
	}

	async function retryChapter(): Promise<void> {
		await place?.flush();
		attempt++;
	}

	function retryable(error: unknown): boolean {
		return !(error instanceof Problem) || !['not-found', 'book-broken', 'book-locked', 'book-too-large', 'book-unsupported', 'file-missing', 'file-changed'].includes(error.kind);
	}
</script>

<svelte:head><title>{title ? title + ' - Almagest' : 'Almagest'}</title></svelte:head>
<svelte:window onkeydown={key} />

<main class="reader" data-page-theme={reading.value.paper} bind:this={root}>
	<header class={[!shown && 'faded']} role="presentation" onpointerenter={showHeader} onfocusin={showHeader}>
		<a href={back} data-sveltekit-reload aria-label="Back to the book"><Icon name="arrow-left" /></a>
		<!-- A note stands in the place of the title, so the words of the book never move because of it. -->
		<span class={[note ? 'note' : 'title']} role={note ? 'status' : undefined}>{note || title}</span>
		{#if engine?.ready && !problem}
			<button type="button" aria-label="Contents" onclick={() => sheet = 'contents'}><Icon name="list" /></button>
			<button type="button" aria-label="Reading appearance" onclick={() => sheet = 'appearance'}>Aa</button>
		{/if}
	</header>

	<div class="book">
		<div class={['pages', (problem || !engine?.ready) && 'hidden']} bind:this={area} inert={!!problem || !engine?.ready}></div>
		{#if problem || pdf || !engine?.ready}
			<section class="waiting">
				{#if title}<h1>{title}</h1>{/if}
				{#if problem}
					<p>{problem instanceof CopyFailure ? copyMessage(problem.reason, session.isOwner) : explain(problem)}</p>
					{#if retryable(problem)}<Button onclick={retryChapter}>Try again</Button>{/if}
					<a href={back} data-sveltekit-reload>Back to the book</a>
				{:else if pdf}
					<p>Reading PDF files comes soon.</p>
					<a href={back} data-sveltekit-reload>Back to the book</a>
				{:else if loadingCopy}
					<p>Fetching the book from its storage &middot; {size(loadingCopy.copied)} of {size(loadingCopy.total)}</p>
					<progress aria-label="Fetching the book" max={loadingCopy.total || 1} value={loadingCopy.copied}></progress>
					<p>This happens once. It opens by itself when it is here.</p>
				{:else}
					<p>Opening the book.</p>
				{/if}
			</section>
		{:else if engine?.scrolls}
			{#if engine.chapterStart && !engine.atStart}
				<div class="edge top"><Button onclick={() => void engine?.previous()}>Previous chapter</Button></div>
			{/if}
			{#if engine.chapterEnd}
				<div class="edge bottom"><Button onclick={() => void engine?.next()}>{engine.atEnd ? 'The end' : 'Next chapter'}</Button></div>
			{/if}
		{/if}
	</div>

	{#if engine?.ready && !problem}
		<div class="line" role="progressbar" aria-label="Read so far" aria-valuemin="0" aria-valuemax="100" aria-valuenow={percent}>
			<div style:width={percent + '%'}></div>
		</div>
		<footer>
			<span class="chapter">{engine.chapter}</span>
			<!-- It stands in the place of the pages, so that it covers no words of the book. -->
			{#if engine.back !== null}
				<div class="jump">
					<button type="button" onclick={() => void engine?.goBack()}>Back to {Math.round(engine.back * 100)} %</button>
					<button type="button" aria-label="Dismiss the previous place" onclick={() => engine?.dismissBack()}><Icon name="x" /></button>
				</div>
			{:else if engine.fixed}
				<span>Page {engine.chapterPage} of {engine.chapterPages}</span>
			{:else if !engine.scrolls}
				<span>{engine.pagesLeft ? count(engine.pagesLeft, 'page') + ' left in this chapter' : 'Last page of this chapter'}</span>
			{/if}
			<span>{percent} %</span>
		</footer>
	{/if}

	{#if place?.newer && engine?.ready && !problem}
		<Sheet title="A newer reading place">
			<p>You went on reading on another device.</p>
			<p>{[place.newer.device, `${Math.round(place.newer.totalProgression * 100)} %`, place.newer.updatedAt && dateTime(place.newer.updatedAt)].filter(Boolean).join(' \u00b7 ')}</p>
			<div class="actions">
				<Button kind="primary" onclick={() => choose('theirs')}>Go there</Button>
				<Button onclick={() => choose('mine')}>Stay here</Button>
			</div>
		</Sheet>
	{:else if sheet === 'contents' && engine}
		<Contents items={engine.toc} fraction={engine.fraction} current={engine.current} chapterAt={(fraction) => engine?.chapterAt(fraction) ?? ''} open={jump} {close} />
	{:else if sheet === 'appearance'}
		<Sheet title="Reading appearance" {close}><Controls fixed={engine?.fixed} /></Sheet>
	{:else if sheet === 'outside'}
		<Outside address={outside} {close} />
	{:else if sheet === 'end'}
		<Sheet title="The end" {close}>
			{#if finished}<p>Marked as finished.</p>{/if}
			{#if stateProblem}<p role="status">{explain(stateProblem)}</p>{/if}
			<div class="actions">
				{#if finished}<Button busy={stateBusy} onclick={() => void undo?.()}>Undo</Button>{/if}
				<a href={back} data-sveltekit-reload>Back to the book</a>
				{#if nextBook}
					<a href={resolve('/read/[book]/[[edition]]', { book: nextBook.id })} data-sveltekit-reload>Next: {nextBook.title}</a>
				{/if}
			</div>
		</Sheet>
	{/if}
</main>

<style>
	.reader { display: flex; flex-direction: column; height: 100dvh; overflow: hidden; padding: env(safe-area-inset-top) env(safe-area-inset-right) env(safe-area-inset-bottom) env(safe-area-inset-left); background: var(--page-bg); color: var(--page-text); }
	header, footer { display: flex; align-items: center; gap: .5rem; padding: .35rem .75rem; font-size: var(--text-label); }
	header { transition: opacity .2s ease; }
	/* The first tap on the hidden header only shows it. Without the second rule it would also press a button that nobody sees. */
	header.faded { opacity: 0; }
	header.faded :is(a, button) { pointer-events: none; }
	@media (prefers-reduced-motion: reduce) { header { transition: none; } }
	.note { flex: 1; min-width: 0; text-align: center; line-height: 1.25; text-wrap: balance; }
	.title { flex: 1; text-align: center; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
	header a, header button, .jump button { display: inline-flex; align-items: center; justify-content: center; min-width: 44px; min-height: 44px; border: 0; border-radius: .75rem; color: inherit; background: transparent; cursor: pointer; }
	.book { flex: 1; position: relative; min-width: 0; min-height: 0; }
	.pages { width: 100%; height: 100%; }
	.hidden { visibility: hidden; }
	.waiting { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: safe center; padding: 1rem; overflow: auto; overflow-wrap: anywhere; text-align: center; }
	.waiting a { color: var(--page-link); min-height: 44px; align-content: center; }
	.waiting progress { width: min(28rem, 100%); }
	progress { accent-color: var(--accent); }
	/* One line, always of the same height. With a second line for a long name, the page and its words would move. */
	footer { justify-content: space-between; height: 2.9rem; gap: .75rem; white-space: nowrap; }
	footer > span { overflow: hidden; text-overflow: ellipsis; }
	footer > span:last-child { flex: none; }
	.line { flex: none; margin-inline: .75rem; height: 3px; border-radius: 3px; overflow: hidden; background: color-mix(in srgb, var(--page-text) 20%, transparent); }
	.line div { height: 100%; background: var(--accent); }
	.chapter { flex: 1 1 0; min-width: 3rem; }
	.edge { position: absolute; inset-inline: 0; display: flex; justify-content: center; pointer-events: none; }
	.edge :global(button) { pointer-events: auto; background: var(--surface); }
	.top { top: 0; }
	.bottom { bottom: 0; }
	.jump { flex: none; display: flex; align-items: center; margin-block: -.35rem; }
	.actions { display: flex; flex-wrap: wrap; gap: .75rem; align-items: center; }
	.actions a { color: var(--link); }
</style>
