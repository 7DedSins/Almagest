<script lang="ts" generics="Item extends { id: string }">
	import { untrack } from 'svelte';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import type { Pages } from '#lib/api/pages.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';

	// Stands below every list that grows: it reads the first page, the next ones, and all of them again after a change on the server.
	let { pages }: { pages: Pages<Item> } = $props();
	// The place below the last item.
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
