<script lang="ts">
	import type { BookSummary } from '#lib/api/types.js';
	import { drawn } from './drawn.js';
	import { coverAddress, coverColour, coverSet } from '#lib/books/covers.js';

	let { book, sizes }: { book: BookSummary; sizes: string } = $props();
	const key = $derived(book.cover?.key ?? '');
	const src = $derived(coverAddress(key, 320));
	const srcset = $derived(coverSet(key));
	// The address of a picture that did not load, for example because somebody deleted /data/derived.
	let failed = $state<string>();
	const art = $derived(!src || failed === src ? drawn(book.title) : undefined);
</script>

<div class="cover" style:--cover={coverColour(book.cover)}>
	{#if src && failed !== src}
		{#key src}
			<img alt="" loading="lazy" decoding="async" {srcset} {sizes} {src} onerror={() => (failed = src)} />
		{/key}
	{:else if art}
		<div class="fallback" aria-hidden="true" style:--art-top={art.top} style:--art-bottom={art.bottom} style:--art-light={art.light}>
			<svg viewBox="0 0 120 180">
				{#if art.pattern === 0}
					{#each [9, 18, 27, 36, 45] as radius (radius)}
						<circle cx={art.moon} cy="74" r={radius} fill="none" stroke="var(--art-light)" opacity=".55" />
					{/each}
				{:else if art.pattern === 1}
					<circle cx={art.moon} cy="58" r="13" fill="var(--art-light)" />
					{#each art.mountains as d, i (i)}
						<path {d} fill={i % 2 ? 'var(--art-top)' : 'var(--art-bottom)'} />
					{/each}
				{:else if art.pattern === 2}
					{#each art.rays as ray, i (i)}
						<line x1="60" y1="84" x2={ray.x} y2={ray.y} stroke="var(--art-light)" stroke-width={ray.width} opacity=".55" />
					{/each}
				{:else}
					<path d="M60 48a30 30 0 1 0 24 48 25 25 0 1 1-24-48z" fill="var(--art-light)" />
				{/if}
				{#each art.stars as star, i (i)}
					<circle cx={star.x} cy={star.y} r={star.radius} opacity={star.opacity} fill="var(--cover-star)" />
				{/each}
			</svg>
			<div class="foot">
				<span class="title">{book.title}</span>
				<span class="authors">{book.authors.map(({ name }) => name).join(', ')}</span>
			</div>
		</div>
	{/if}
</div>

<style>
	.cover {
		position: relative;
		aspect-ratio: var(--cover-ratio);
		overflow: hidden;
		border-radius: var(--radius-cover);
		background: var(--cover, var(--surface-raised));
		box-shadow: var(--shadow-cover);
	}

	img, .fallback {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
	}

	img {
		object-fit: cover;
	}

	.fallback {
		container-type: inline-size;
		background: linear-gradient(155deg, var(--art-top), var(--art-bottom));
	}

	svg {
		display: block;
		width: 100%;
		height: 100%;
	}

	.foot {
		position: absolute;
		inset: auto 0 0;
		min-height: 37%;
		display: grid;
		align-content: space-between;
		gap: var(--space-1);
		padding: 7cqi;
		background: var(--cover-foot);
		color: var(--cover-ink);
		line-height: var(--leading-tight);
		overflow-wrap: anywhere;
	}

	.title, .authors {
		display: -webkit-box;
		-webkit-box-orient: vertical;
		overflow: hidden;
	}

	.title {
		font-family: var(--font-display);
		font-size: 11cqi;
		-webkit-line-clamp: 3;
		line-clamp: 3;
	}

	.authors {
		font-size: 7cqi;
		color: var(--cover-byline);
		-webkit-line-clamp: 2;
		line-clamp: 2;
	}
</style>
