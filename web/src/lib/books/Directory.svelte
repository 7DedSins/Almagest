<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { keepPages, Pages } from '#lib/api/pages.svelte.js';
	import type { Group } from '#lib/api/types.js';
	import SourceNotice from '#lib/library/SourceNotice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import GroupList from './GroupList.svelte';
	import ListEnd from './ListEnd.svelte';

	const pages = keepPages('all author', () => new Pages<Group>(({ after, limit, signal }) => ask('listAuthors', { query: { after, limit } }, signal), 100));
</script>

<Page title="Authors">
	<div class="list">
		<SourceNotice sources={pages.sources} />
		{#if pages.items.length}
			<GroupList items={pages.items} grouped />
		{:else if pages.started && !pages.problem}
			<p>There are no authors yet. They come from inside your books.</p>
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
