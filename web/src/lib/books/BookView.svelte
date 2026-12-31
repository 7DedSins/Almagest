<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { load } from '#lib/api/loader.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import NotFound from '#lib/ui/NotFound.svelte';
	import BookDetails from './BookDetails.svelte';

	let { id }: { id: string } = $props();

	const book = load((signal) => ask('getBook', { path: { id } }, signal));
</script>

{#if book.problem?.kind === 'not-found'}
	<NotFound />
{:else}
	{#if book.problem}
		<div class="problem">
			<Notice kind={book.data ? 'warning' : 'danger'}>
				{explain(book.problem)}
				{#snippet action()}
					<Button busy={book.busy} onclick={() => book.run()}>Try again</Button>
				{/snippet}
			</Notice>
		</div>
	{/if}
	{#if book.data}
		<!-- The server answers a change with the whole book, so nobody has to wait for a second question. -->
		<BookDetails book={book.data} onchange={(changed) => (book.data = changed)} />
	{:else if !book.problem}
		<Loading />
	{/if}
{/if}

<style>
	.problem {
		margin-bottom: var(--space-4);
	}
</style>
