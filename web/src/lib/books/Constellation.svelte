<script lang="ts">
	import type { ShelfCard } from '#lib/api/types.js';
	import Icon from '#lib/ui/Icon.svelte';
	import Card from './Card.svelte';

	let { title, cards, href, progress, editions }: {
		title: string;
		cards: ShelfCard[];
		href?: string;
		progress?: number[];
		editions?: (string | null)[];
	} = $props();

	const id = $props.id();
	const heights = [6, 22, 0, 16, 10, 26, 4, 18];
	let sweep = $state<HTMLUListElement>();
	let width = $state(0);
	let earlier = $state(false);
	let more = $state(false);
	let lines = $state<{ from: number[]; to: number[]; x: number; y: number }[]>([]);

	$effect(() => {
		void cards;
		if (!sweep) return;

		const row = sweep;
		const covers = Array.from(row.querySelectorAll('[data-card-cover]'));
		const observer = new ResizeObserver(measure);

		function measure() {
			updateEnds(row);
			const origin = row.getBoundingClientRect();
			const points = covers.map((cover) => {
				const box = cover.getBoundingClientRect();
				return [box.left - origin.left + row.scrollLeft, box.top - origin.top + box.height / 2, box.width];
			});
			width = (points.at(-1)?.[0] ?? 0) + (points.at(-1)?.[2] ?? 0);
			lines = points.slice(0, -1).map((from, i) => {
				const to = points[i + 1];
				return { from, to, x: (from[0] + from[2] + to[0]) / 2, y: (from[1] + to[1]) / 2 - 14 + i % 3 * 12 };
			});
		}

		observer.observe(row);
		covers.forEach((cover) => observer.observe(cover));
		measure();
		return () => observer.disconnect();
	});

	function updateEnds(row: HTMLUListElement) {
		// scrollLeft can have a fraction of a pixel. Leave one pixel of room for rounding at either end.
		earlier = row.scrollLeft > 1;
		more = row.scrollLeft + row.clientWidth < row.scrollWidth - 1;
	}

	function move(direction: -1 | 1) {
		if (!sweep || !(direction < 0 ? earlier : more)) return;

		const smooth = matchMedia('(prefers-reduced-motion: no-preference)').matches;
		sweep.scrollBy({ left: direction * sweep.clientWidth * .8, behavior: smooth ? 'smooth' : 'instant' });
	}
</script>

<section aria-labelledby={id}>
	<div class="heading">
		<h2 {id}>{title}</h2>
		{#if earlier || more}
			<div class="controls">
				<button type="button" aria-label={'Earlier books in ' + title} aria-disabled={!earlier} onclick={() => move(-1)}>
					<Icon name="arrow-left" />
				</button>
				<button type="button" aria-label={'More books in ' + title} aria-disabled={!more} onclick={() => move(1)}>
					<span class="forward"><Icon name="arrow-left" /></span>
				</button>
			</div>
		{/if}
	</div>
	<ul class="sweep" role="list" bind:this={sweep} onscroll={(event) => updateEnds(event.currentTarget)}>
		{#each cards as card, i (card.id)}
			<li style:--offset={heights[i % heights.length] + 'px'}>
				<Card {card} progress={progress?.[i]} edition={editions?.[i]} />
			</li>
		{/each}
		{#if href}
			<li class="end"><a {href} aria-label={'See all: ' + title}>See all</a></li>
		{/if}
		{#if lines.length}
			<li class="drawing" role="presentation" aria-hidden="true">
				<svg {width} aria-hidden="true">
					{#each lines as { from, to, x, y }, i (i)}
						<path d={`M${from[0] + from[2] / 2} ${from[1]} L${x} ${y} L${to[0] + to[2] / 2} ${to[1]}`} fill="none" stroke="var(--accent)" opacity=".65" />
						<circle cx={x} cy={y} r="9" fill="var(--glow-warm)" />
						<circle data-constellation-star cx={x} cy={y} r="3.2" fill="var(--accent)" />
					{/each}
				</svg>
			</li>
		{/if}
	</ul>
</section>

<style>
	section { min-width: 0; margin-block: 1.6rem; }
	section::after {
		content: '';
		display: block;
		height: 1px;
		background: linear-gradient(90deg, transparent, var(--secondary), var(--accent), transparent);
		opacity: .4;
	}
	.heading { display: flex; align-items: center; justify-content: space-between; gap: .5rem; }
	.controls { display: none; flex: none; gap: .35rem; }
	.controls button {
		display: grid;
		place-items: center;
		width: 44px;
		height: 44px;
		padding: 0;
		border: 1px solid var(--border-control);
		border-radius: 50%;
		background: var(--surface-glass);
		color: var(--text);
		cursor: pointer;
	}
	.controls button[aria-disabled='true'] { color: var(--text-muted); opacity: .6; cursor: default; }
	.forward { display: flex; transform: scaleX(-1); }
	h2 { min-width: 0; display: flex; align-items: center; gap: .65rem; margin: 0; font-size: 1.2rem; }
	h2::before { content: ''; flex: none; width: 9px; height: 9px; border-radius: 50%; background: var(--accent); box-shadow: 0 0 0 5px var(--glow-warm); }
	.sweep {
		position: relative;
		display: flex;
		gap: 26px;
		overflow-x: auto;
		scrollbar-width: none;
		margin: 0 calc(-1 * var(--gutter));
		padding: 16px var(--gutter) 10px;
		scroll-padding-inline: var(--gutter);
		mask-image: linear-gradient(to right, transparent, black var(--gutter), black calc(100% - var(--gutter)), transparent);
		list-style: none;
	}
	.sweep::-webkit-scrollbar { display: none; }
	li { position: relative; flex: 0 0 112px; z-index: 1; min-width: 0; padding-top: var(--offset, 0px); }
	.end { display: grid; place-items: center; }
	.end a { display: grid; place-items: center; min-height: var(--tap-min); min-width: var(--tap-min); color: var(--link); }
	.drawing { position: absolute; inset: 0 auto 0 0; z-index: 0; pointer-events: none; }
	svg { height: 100%; display: block; }

	@media (hover: hover) and (pointer: fine) { .controls { display: flex; } }
	@media (width >= 37.5em) { li { flex-basis: 124px; } }
	@media (width >= 68.75em) { li { flex-basis: 136px; } .sweep { gap: 34px; } }
</style>
