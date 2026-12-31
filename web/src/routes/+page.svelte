<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import { load } from '#lib/api/loader.svelte.js';
	import FirstSteps from '#lib/library/FirstSteps.svelte';
	import ScanProgress from '#lib/library/ScanProgress.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';

	const home = load((signal) => ask('getHome', undefined, signal));
	const books = $derived(home.data?.libraries.reduce((sum, library) => sum + library.books, 0) ?? 0);
	const numbers = new Intl.NumberFormat('en');
	const libraries = $derived(home.data?.libraries.length ?? 0);
</script>

<Page title="Your library">
	<div class="home">
		{#if home.data}
			{#if home.problem}
				<Notice kind="warning">
					{explain(home.problem)}
					{#snippet action()}
						<Button busy={home.busy} onclick={() => home.run()}>Try again</Button>
					{/snippet}
				</Notice>
			{/if}
			{#if books === 0}
				<FirstSteps libraries={home.data.libraries} onchange={() => home.run()} />
			{:else}
				<p>{numbers.format(books)} {books === 1 ? 'book' : 'books'} in {numbers.format(libraries)} {libraries === 1 ? 'library' : 'libraries'}</p>
				{#if live.scan}
					<ScanProgress scan={live.scan} />
				{/if}
				<Notice>The covers come with the next step.</Notice>
			{/if}
		{:else if home.problem}
			<Notice kind="danger">
				{explain(home.problem)}
				{#snippet action()}
					<Button busy={home.busy} onclick={() => home.run()}>Try again</Button>
				{/snippet}
			</Notice>
		{:else}
			<Loading />
		{/if}
	</div>
</Page>

<style>
	.home {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-4);
	}

	p {
		margin: 0;
	}
</style>
