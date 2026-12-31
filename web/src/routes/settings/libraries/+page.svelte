<script lang="ts">
	import { tick } from 'svelte';
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import { load } from '#lib/api/loader.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import AddLibrary from '#lib/library/AddLibrary.svelte';
	import LibraryCard from '#lib/library/LibraryCard.svelte';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import NotFound from '#lib/ui/NotFound.svelte';
	import Page from '#lib/ui/Page.svelte';

	// The end of a scan is a change in the library, so this list is read again by itself.
	const scans = load(async (signal) => (session.isOwner ? ask('listScans', undefined, signal) : undefined));

	let adding = $state(false);
	let starting = $state(false);
	let problem = $state.raw<unknown>();
	let picker: HTMLDivElement | undefined = $state();
	let addButton: ReturnType<typeof Button> | undefined = $state();

	async function refresh() {
		await Promise.all([libraries.refresh(), scans.run()]);
	}

	async function scanAll() {
		starting = true;
		problem = undefined;

		try {
			await ask('startScan', { body: { id: '' } });
			await refresh();
		} catch (error) {
			problem = error;
		} finally {
			starting = false;
		}
	}

	async function openPicker() {
		adding = true;
		await tick();
		picker?.focus();
	}

	async function added() {
		await refresh();
		adding = false;
		await tick();
		addButton?.focus();
	}
</script>

{#if session.isOwner}
	<Page title="Libraries and scans">
		{#snippet actions()}
			{#if !live.scan}
				<Button busy={starting} onclick={scanAll}>Scan all</Button>
			{/if}
		{/snippet}

		<div class="content">
			{#if problem}
				<Notice kind="danger">{explain(problem)}</Notice>
			{/if}

			{#if libraries.problem}
				<Notice kind={libraries.list ? 'warning' : 'danger'}>
					{explain(libraries.problem)}
					{#snippet action()}
						<Button busy={libraries.busy} onclick={() => libraries.refresh()}>Try again</Button>
					{/snippet}
				</Notice>
			{/if}

			{#if scans.problem}
				<Notice kind={scans.data ? 'warning' : 'danger'}>
					{explain(scans.problem)}
					{#snippet action()}
						<Button busy={scans.busy} onclick={() => scans.run()}>Try scans again</Button>
					{/snippet}
				</Notice>
			{:else if !scans.data}
				<Loading label="Loading scans" />
			{/if}

			{#if libraries.list}
				{#each libraries.list as library (library.id)}
					<LibraryCard {library} runs={scans.data?.items ?? []} onchange={refresh} />
				{/each}
				{#if adding || libraries.list.length === 0}
					<div bind:this={picker} tabindex="-1">
						<AddLibrary ondone={added} />
					</div>
				{:else}
					<div><Button bind:this={addButton} onclick={openPicker}>Add a library</Button></div>
				{/if}
			{:else if !libraries.problem}
				<Loading label="Loading libraries" />
			{/if}

			<p>A scan of the command <code>almagest scan</code> is not shown while it runs.</p>
		</div>
	</Page>
{:else}
	<NotFound />
{/if}

<style>
	.content {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-5);
		overflow-wrap: anywhere;
	}

	p {
		margin: 0;
		color: var(--text-muted);
	}
</style>
