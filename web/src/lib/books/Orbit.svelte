<script lang="ts">
	import type { BookSummary } from '#lib/api/types.js';
	import { coverColour } from './covers.js';
	import Cover from './Cover.svelte';

	let { book, progress }: { book: BookSummary; progress?: number } = $props();
	const distance = 186;
	const angle = $derived((progress ?? 0) / 100 * 2 * Math.PI - Math.PI / 2);
</script>

<div class="orbit" aria-hidden="true" style:--cover-glow={coverColour(book.cover)}>
	<svg viewBox="-200 -200 400 400" aria-hidden="true">
		<circle r={distance} fill="none" stroke="var(--border-control)" opacity=".55" />
		<circle r="168" fill="none" stroke="var(--border-control)" stroke-dasharray="2 7" opacity=".67" />
		{#if progress !== undefined}
			<circle r={distance} pathLength="100" fill="none" stroke="var(--accent)" stroke-width="2" stroke-dasharray={progress + ' 100'} transform="rotate(-90)" stroke-linecap="round" />
			<g transform={`translate(${distance * Math.cos(angle)} ${distance * Math.sin(angle)})`}>
				<circle r="14" fill="var(--glow-warm)" />
				<circle r="6" fill="var(--accent)" />
			</g>
		{/if}
	</svg>
	<div class="cover"><Cover {book} sizes="(min-width: 68.75em) 215px, 172px" /></div>
</div>

<style>
	.orbit {
		position: relative;
		display: grid;
		place-items: center;
		min-width: 0;
		width: min(100%, 420px);
		aspect-ratio: 1;
		margin-inline: auto;
		background: radial-gradient(closest-side, color-mix(in srgb, var(--cover-glow, var(--wash-tint)) var(--cover-halo-strength), transparent), transparent);
	}

	svg { position: absolute; inset: 0; width: 100%; height: 100%; }
	.cover { width: min(54%, 172px); }

	@media (width >= 68.75em) { .cover { width: min(54%, 215px); } }
</style>
