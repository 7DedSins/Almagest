<script lang="ts">
	import { resolve } from '$app/paths';
	import type { ShelfCard } from '#lib/api/types.js';
	import { count } from '#lib/ui/words.js';
	import { coverColour } from './covers.js';
	import Cover from './Cover.svelte';
	import { volumeTitle } from './names.js';

	let { card, folderHref, wide = false, volume, progress, edition }: {
		card: ShelfCard;
		folderHref?: (id?: string) => string;
		wide?: boolean;
		volume?: { id: string; name: string };
		progress?: number;
		edition?: string | null;
	} = $props();

	const book = $derived(card.book);
	const folder = $derived(card.folder);
	const group = $derived(folder ?? card.series);
	const cover = $derived(group ? { ...book, title: group.name } : book);
	const authors = $derived(book.authors.map(({ name }) => name).join(', '));
	const series = $derived(volume ? book.series.find(({ id }) => id === volume.id) : book.series[0]);
	const title = $derived(volume ? volumeTitle(book.title, volume.name) : cover.title);
	const totals = $derived(group ? (wide && folder ? count(folder.folders, 'series', 'series') + ', ' : '') + count(card.books, 'book') : '');
	const href = $derived(edition
		? resolve('/read/[book]/[[edition]]', { book: book.id, edition })
		: folder
		? folderHref?.(folder.id) ?? resolve('/books') + '?view=folders&folder=' + encodeURIComponent(folder.id)
		: resolve('/') + (card.series ? 'series/' + encodeURIComponent(card.series.id) : 'book/' + encodeURIComponent(book.id)));
</script>

<!-- The words inside are the name of the link: title first, then the authors and the number of books. -->
<a {href} aria-label={edition !== undefined ? 'Go on reading ' + title : undefined} class={[wide && 'wide']} style:--card-colour={coverColour(book.cover)}>
	<div class={['art', group && !wide && 'pile']} aria-hidden="true" data-card-cover>
		<Cover book={cover} sizes="(min-width: 37.5em) 10rem, 8rem" />
	</div>
	<div class="caption">
		<div class={['title', volume && series?.number && 'numbered']}>
			{#if volume && series?.number}<span class="number" aria-hidden="true">{series.number}</span>{/if}
			<strong>
				{#if title !== cover.title}
					<span aria-hidden="true">{title}</span><span class="only-heard">{cover.title}</span>
				{:else}
					{title}
				{/if}
			</strong>
		</div>
		{#if authors}<span class={wide ? 'only-heard' : 'line'}>{authors}</span>{/if}
		{#if totals}
			<span class="line">{totals}</span>
		{:else if series && !volume}
			<span class="line">{series.name} {series.number}</span>
		{/if}
		{#if !group && book.missing}<span class="line">File not found</span>{/if}
		{#if progress !== undefined}
			<progress max="100" value={progress} aria-label={progress + ' percent read'}></progress>
		{/if}
	</div>
</a>

<style>
	a {
		display: grid;
		align-content: start;
		gap: .65rem;
		min-width: var(--tap-min);
		min-height: var(--tap-min);
		color: var(--text);
		text-decoration: none;
		overflow-wrap: anywhere;
	}

	a:hover strong { text-decoration: underline; }

	.art { position: relative; isolation: isolate; }

	.pile::before, .pile::after, .wide .art::before, .wide .art::after {
		content: '';
		position: absolute;
		z-index: -1;
		inset: 0;
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-cover);
		background: var(--card-colour, var(--surface-raised));
		box-shadow: var(--shadow-cover);
	}

	.pile::before { transform: translate(8px, -8px); filter: brightness(.55); }
	.pile::after { transform: translate(4px, -4px); filter: brightness(.8); }

	.wide {
		grid-template-columns: minmax(3.25rem, 36%) minmax(0, 1fr);
		align-items: center;
		gap: 1rem;
		padding: 1rem;
		border: 1px solid var(--border-control);
		border-radius: 20px;
		background: linear-gradient(135deg, color-mix(in srgb, var(--card-colour, var(--secondary)) 17%, transparent), transparent 60%), var(--surface);
	}

	.wide .art { width: min(56px, 64%); justify-self: center; }
	.wide .art::before, .wide .art::after { transform-origin: 50% 130%; }
	.wide .art::before { transform: rotate(-17deg); }
	.wide .art::after { transform: rotate(17deg); }

	/* The bar stands between the cover and the title, but in the name of the link it comes last. */
	.caption { display: grid; }
	.caption progress { order: -1; }
	.title { line-height: var(--leading-tight); }
	.numbered { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: .4rem; align-items: baseline; }
	.number { font: 500 1.55rem/1 var(--font-display); color: var(--accent); }
	.line { display: block; color: var(--text-muted); font-size: var(--text-label); }
	progress { display: block; width: 100%; height: .35rem; margin-bottom: .4rem; accent-color: var(--accent); }
</style>
