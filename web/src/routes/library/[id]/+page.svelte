<script lang="ts">
	import { page } from '$app/state';
	import { explain } from '#lib/api/explain.js';
	import Browser from '#lib/books/Browser.svelte';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import NotFound from '#lib/ui/NotFound.svelte';

	const library = $derived(libraries.list?.find(({ id }) => id === page.params.id));
</script>

{#if library}
	<Browser {library} />
{:else if libraries.list}
	<NotFound />
{:else if libraries.problem}
	<Notice kind="danger">
		{explain(libraries.problem)}
		{#snippet action()}
			<Button busy={libraries.busy} onclick={() => libraries.refresh()}>Try again</Button>
		{/snippet}
	</Notice>
{:else}
	<Loading />
{/if}
