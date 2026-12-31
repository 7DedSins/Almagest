<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { keepPages, Pages } from '#lib/api/pages.svelte.js';
	import type { Group } from '#lib/api/types.js';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import GroupList from './GroupList.svelte';
	import ListEnd from './ListEnd.svelte';

	// The list of all authors, or of all series.
	let { kind }: { kind: 'author' | 'series' } = $props();

	const title = $derived(kind === 'author' ? 'Authors' : 'Series');
	const pages = $derived.by(() => {
		const question = kind === 'author' ? 'listAuthors' : 'listSeries';

		return keepPages('all ' + kind, () => new Pages<Group>(({ after, limit, signal }) => ask(question, { query: { after, limit } }, signal), 100));
	});
</script>

<Page {title}>
	<div class="list">
		<SourceNotice sources={pages.sources} />
		{#if pages.items.length}
			<GroupList items={pages.items} {kind} />
		{:else if pages.started && !pages.problem}
			<p>There are no {title.toLowerCase()} yet. They come from inside your books.</p>
		{/if}
		<ListEnd {pages} />
	</div>
</Page>

<style>
	.list {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-4);
	}

	p {
		margin: 0;
	}
</style>
