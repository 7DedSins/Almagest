<script lang="ts">
	import { untrack, type Snippet } from 'svelte';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import { keepPages, Pages, type PageQuestion } from '#lib/api/pages.svelte.js';
	import type { ShelfCard } from '#lib/api/types.js';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Shelf from './Shelf.svelte';

	let { address, question, empty }: {
		address: string;
		question: PageQuestion<ShelfCard>;
		empty: Snippet;
	} = $props();

	// The same address gives the same list again, also after a visit to a book.
	const pages = $derived(keepPages(address, () => new Pages(question)));
	// The place below the last card.
	let end = $state<HTMLDivElement>();

	$effect(() => {
		const list = pages;
		const version = live.version;

		untrack(() => {
			if (version > list.version) {
				list.version = version;
				void list.again();
			} else if (!list.started && !list.problem) {
				void list.more();
			}
		});
	});

	$effect(() => {
		const list = pages;

		// The place is not on the page while a problem is shown, so a broken connection is not asked again and again.
		if (!end || list.busy) {
			return;
		}

		// The next page is read one screen before somebody gets there.
		const observer = new IntersectionObserver((entries) => {
			if (entries.some((entry) => entry.isIntersecting)) {
				void list.more();
			}
		}, { rootMargin: `0px 0px ${window.innerHeight}px 0px` });
		observer.observe(end);

		return () => observer.disconnect();
	});
</script>

<div class="list">
	<SourceNotice sources={pages.sources} />
	{#if pages.items.length}
		<Shelf cards={pages.items} />
	{:else if pages.started && !pages.problem}
		{@render empty()}
	{/if}

	{#if pages.problem}
		<Notice kind={pages.started ? 'warning' : 'danger'}>
			{explain(pages.problem)}
			{#snippet action()}
				<Button onclick={() => pages.more()}>Try again</Button>
			{/snippet}
		</Notice>
	{:else if !pages.started || (pages.busy && !pages.ended)}
		<Loading />
	{:else if !pages.ended}
		<div bind:this={end}>
			<Button onclick={() => pages.more()}>Show more</Button>
		</div>
	{/if}
</div>

<style>
	.list {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-4);
	}
</style>
