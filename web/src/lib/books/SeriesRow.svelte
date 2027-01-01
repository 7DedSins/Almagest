<script lang="ts">
	import { resolve } from '$app/paths';
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { load } from '#lib/api/loader.svelte.js';
	import type { ShelfFolder } from '#lib/api/types.js';
	import Button from '#lib/ui/Button.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Constellation from './Constellation.svelte';

	let { folder }: { folder?: ShelfFolder } = $props();
	let row = $state<HTMLDivElement>();
	let near = $state(false);
	const title = $derived(folder?.name ?? 'New series');
	const href = $derived(resolve('/books') + (folder
		? '?view=folders&folder=' + encodeURIComponent(folder.id)
		: '?view=series&order=added'));
	const result = load(async (signal) => {
		if (near) {
			return ask('listShelf', { query: folder
				? { view: 'folders', folder: folder.id, limit: 12 }
				: { view: 'series', order: 'added', limit: 12 } }, signal);
		}
	});

	$effect(() => {
		if (!row || near) return;

		const observer = new IntersectionObserver(([entry]) => {
			if (entry.isIntersecting) near = true;
		}, { rootMargin: '120px 0px' });
		observer.observe(row);

		return () => observer.disconnect();
	});
</script>

<div bind:this={row} class={[!result.data && !result.problem && 'waiting']}>
	{#if result.problem}
		<Notice kind={result.data ? 'warning' : 'danger'}>
			{explain(result.problem)}
			{#snippet action()}
				<Button busy={result.busy} onclick={() => result.run()}>Try again</Button>
			{/snippet}
		</Notice>
	{/if}
	{#if !result.data && !result.problem}
		<h2>{title}</h2>
	{:else if result.data?.items.length}
		<Constellation {title} cards={result.data.items} {href} />
	{/if}
</div>

<style>
	.waiting { min-height: 14rem; padding-top: 1.6rem; }
	h2 { margin: 0; font-size: 1.2rem; }
</style>
