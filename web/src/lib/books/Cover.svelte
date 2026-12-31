<script lang="ts">
	import type { BookSummary } from '#lib/api/types.js';
	import { coverAddress, coverColour, coverSet } from '#lib/books/covers.js';

	let { book, sizes }: { book: BookSummary; sizes: string } = $props();
	const key = $derived(book.cover?.key ?? '');
	const src = $derived(coverAddress(key, 320));
	const srcset = $derived(coverSet(key));
	// The address of a picture that did not load, for example because somebody deleted /data/derived.
	let failed = $state<string>();
</script>

<div class="cover" style:--cover={coverColour(book.cover)}>
	{#if src && failed !== src}
		{#key src}
			<img alt="" loading="lazy" decoding="async" {srcset} {sizes} {src} onerror={() => (failed = src)} />
		{/key}
	{:else}
		<div class="fallback" aria-hidden="true">
			<span class="title">{book.title}</span>
			<span class="authors">{book.authors.map(({ name }) => name).join(', ')}</span>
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
		display: flex;
		flex-direction: column;
		justify-content: center;
		gap: var(--space-1);
		padding: var(--space-2);
		background: var(--surface-raised);
		color: var(--accent-soft);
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
		font-size: var(--text-body);
		-webkit-line-clamp: 3;
		line-clamp: 3;
	}

	.authors {
		font-size: var(--text-caption);
		-webkit-line-clamp: 2;
		line-clamp: 2;
	}
</style>
