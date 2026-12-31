<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import type { Library } from '#lib/api/types.js';
	import Button from '#lib/ui/Button.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import AddLibrary from './AddLibrary.svelte';
	import ScanProgress from './ScanProgress.svelte';

	let { libraries, onchange }: { libraries: Library[]; onchange?: () => void } = $props();

	// The id of the library for which the owner looks for another folder.
	let choosing = $state<string>();
	let starting = $state<string>();
	let scanError = $state('');

	// A library can have several folders. The worst one decides what the page says.
	function storageState(library: Library) {
		for (const state of ['UNREACHABLE', 'STALE', 'NEVER_SCANNED', 'DEGRADED'] as const) {
			if (library.sources.some((source) => source.state === state)) {
				return state;
			}
		}

		return library.sources.length ? 'OK' : 'NEVER_SCANNED';
	}

	const steps = $derived(libraries.map((library) => ({ library, state: storageState(library) })));

	async function scanNow(id: string) {
		if (starting || live.scan || !session.isOwner) {
			return;
		}

		starting = id;
		scanError = '';

		try {
			await ask('startScan', { body: { id } });
			onchange?.();
		} catch (problem) {
			scanError = explain(problem);
		} finally {
			starting = undefined;
		}
	}

	function added() {
		choosing = undefined;
		onchange?.();
	}
</script>

<div class="steps">
	{#if live.scan}
		<ScanProgress scan={live.scan} />
		<p>Your books appear here while Almagest reads them.</p>
	{:else if libraries.length === 0}
		{#if session.isOwner}
			<AddLibrary ondone={added} />
		{:else}
			<p>The owner of this server has not added any books yet.</p>
		{/if}
	{:else}
		{#if scanError}
			<Notice kind="danger">{scanError}</Notice>
		{/if}
		{#each steps as { library, state } (library.id)}
			<section>
				<h2>{library.name}</h2>
				{#if state === 'UNREACHABLE'}
					<p>The storage of this library does not answer.</p>
				{:else if state === 'STALE'}
					<p>Many files were gone at the last scan, so nothing was changed.</p>
				{:else if state === 'NEVER_SCANNED'}
					<p>This library was not scanned yet.</p>
				{:else if state === 'DEGRADED'}
					<p>Almagest could not read some folders during the last scan.</p>
				{:else if library.kind === 'AUDIOBOOK'}
					<p>Audiobooks are not shown yet. That comes with a later version.</p>
				{:else}
					<p>No ebooks were found in this folder. Almagest looks for EPUB, PDF, MOBI, AZW3, FB2 and more.</p>
				{/if}
				{#if session.isOwner && (state === 'NEVER_SCANNED' || library.kind === 'EBOOK')}
					<div class="actions">
						{#if state === 'NEVER_SCANNED'}
							<Button busy={starting !== undefined} onclick={() => scanNow(library.id)}>Scan now</Button>
						{/if}
						{#if library.kind === 'EBOOK' && library.books === 0}
							<Button onclick={() => (choosing = choosing === library.id ? undefined : library.id)}>
								{choosing === library.id ? 'Close folder picker' : 'Choose another folder'}
							</Button>
						{/if}
					</div>
				{/if}
			</section>
			{#if session.isOwner && choosing === library.id}
				<AddLibrary ondone={added} />
			{/if}
		{/each}
	{/if}
</div>

<style>
	.steps, section {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		overflow-wrap: anywhere;
	}

	.steps {
		gap: var(--space-5);
	}

	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}

	h2, p {
		margin: 0;
	}
</style>
