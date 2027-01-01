<script lang="ts">
	import { tick } from 'svelte';
	import { ask, Problem } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import type { Library, ScanRun } from '#lib/api/types.js';
	import Button from '#lib/ui/Button.svelte';
	import Confirm from '#lib/ui/Confirm.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Tag from '#lib/ui/Tag.svelte';
	import { count, dateTime } from '#lib/ui/words.js';
	import { storageWords, waitingRun } from './runs';
	import ScanProgress from './ScanProgress.svelte';

	// One library as its owner sees it: where it is, how its storage is, and what can be done.
	let { library, runs, onchange }: { library: Library; runs: ScanRun[]; onchange?: () => void } = $props();

	const headingId = $props.id();
	const folders = $derived(library.sources.map((source) => ({ source, waiting: waitingRun(runs, source.id) })));
	let starting = $state(false);
	let problem = $state.raw<unknown>();
	let accepting = $state.raw<ScanRun>();
	let removing = $state(false);
	let renaming = $state(false);
	let saving = $state(false);
	let sorting = $state(false);
	let name = $state('');
	let nameError = $state('');
	let field: ReturnType<typeof Field> | undefined = $state();
	let renameButton: ReturnType<typeof Button> | undefined = $state();

	// accept is the number of lost files that a person has just seen. The server refuses it when more are gone by now.
	async function start(id: string, accept = 0) {
		await ask('startScan', { body: { id, accept } });
		onchange?.();
	}

	async function scanNow() {
		starting = true;
		problem = undefined;

		try {
			await start(library.id);
		} catch (error) {
			problem = error;
		} finally {
			starting = false;
		}
	}

	async function acceptLost() {
		if (accepting) {
			await start(accepting.folderId, accepting.lost);
		}
	}

	async function openRename() {
		name = library.name;
		nameError = '';
		problem = undefined;
		renaming = true;
		await tick();
		field?.focus();
	}

	async function closeRename() {
		renaming = false;
		await tick();
		renameButton?.focus();
	}

	async function rename(event: SubmitEvent) {
		event.preventDefault();

		if (saving) {
			return;
		}

		saving = true;
		nameError = '';
		problem = undefined;

		try {
			await ask('renameLibrary', { path: { id: library.id }, body: { name: name.trim() } });
			onchange?.();
			await closeRename();
		} catch (error) {
			if (error instanceof Problem && error.kind === 'bad-name') {
				nameError = explain(error);
				await tick();
				field?.focus();
			} else {
				problem = error;
			}
		} finally {
			saving = false;
		}
	}

	async function sort(event: Event) {
		const select = event.currentTarget as HTMLSelectElement;
		const sortBy = select.value === 'books' ? 'books' : 'folders';
		sorting = true;
		problem = undefined;

		try {
			await ask('renameLibrary', { path: { id: library.id }, body: { sortBy } });
			onchange?.();
		} catch (error) {
			select.value = library.sortBy;
			problem = error;
		} finally {
			sorting = false;
		}
	}

	async function remove() {
		await ask('removeLibrary', { path: { id: library.id } });
		onchange?.();
	}
</script>

<section class="card" aria-labelledby={headingId}>
	<div>
		<h2 id={headingId}>{library.name}</h2>
		<p class="muted">{count(library.books, 'book')}</p>
		{#if library.kind === 'AUDIOBOOK'}
			<p>Audiobooks are not shown yet.</p>
		{/if}
	</div>

	{#each folders as { source, waiting } (source.id)}
		<div class="folder">
			<p><strong>{source.path}</strong></p>
			<div><Tag tone={source.state === 'OK' ? 'good' : 'warning'}>{storageWords[source.state]}</Tag></div>
			{#if source.detail}
				<p>{source.detail}</p>
			{/if}
			{#if source.lastGoodScanAt}
				<p class="muted">Last good scan <time datetime={source.lastGoodScanAt}>{dateTime(source.lastGoodScanAt)}</time></p>
			{/if}
			{#if waiting}
				<Notice kind="warning">
					{count(waiting.lost, 'file')} {waiting.lost === 1 ? 'was' : 'were'} gone at the last scan, so Almagest changed nothing. Is a disk not connected? Then connect it and scan again.
					{#snippet action()}
						{#if !live.scan}
							<Button busy={starting} onclick={() => (accepting = waiting)}>
								These files are really gone<span class="only-heard"> in {library.name}, {source.path}</span>
							</Button>
						{/if}
					{/snippet}
				</Notice>
			{/if}
		</div>
	{/each}

	{#if live.scan?.libraryId === library.id}
		<ScanProgress scan={live.scan} />
	{/if}
	{#if problem}
		<Notice kind="danger">{explain(problem)}</Notice>
	{/if}

	{#if library.editable}
		<div class="sorting">
			<label>Sort by
				<select value={library.sortBy} onchange={sort} disabled={sorting}>
					<option value="folders">Folders</option>
					<option value="books">What the books say</option>
				</select>
			</label>
			<p class="muted">Folders groups books by where you put them. What the books say groups them by the series saved inside each book.</p>
		</div>
	{/if}

	<div class="actions">
		{#if !live.scan}
			<Button busy={starting} onclick={scanNow}>Scan now<span class="only-heard"> for {library.name}</span></Button>
		{/if}
		{#if library.editable}
			{#if !renaming}
				<Button bind:this={renameButton} onclick={openRename}>Rename<span class="only-heard"> {library.name}</span></Button>
			{/if}
			<Button busy={saving} onclick={() => (removing = true)}>Remove<span class="only-heard"> {library.name}</span></Button>
		{/if}
	</div>

	{#if library.editable && renaming}
		<form method="post" onsubmit={rename}>
			<Field bind:this={field} bind:value={name} label="Name of the library" name="library-name" autocomplete="off" error={nameError || undefined} required />
			<div class="actions">
				<Button kind="primary" type="submit" busy={saving}>Save<span class="only-heard"> the name of {library.name}</span></Button>
				<Button busy={saving} onclick={closeRename}>Cancel<span class="only-heard"> renaming {library.name}</span></Button>
			</div>
		</form>
	{:else if !library.editable}
		<p>This library is in the settings file and can only be changed there. Use sort_by to choose how it is sorted.</p>
	{/if}

</section>

{#if accepting}
	<Confirm
		title={`Are ${count(accepting.lost, 'file')} really gone?`}
		action="These files are really gone"
		onconfirm={acceptLost}
		onclose={() => (accepting = undefined)}
	>
		<p>Their books are marked as missing after the next scans. Your places in them stay.</p>
	</Confirm>
{/if}

{#if removing}
	<Confirm title={`Remove ${library.name}?`} action="Remove" danger onconfirm={remove} onclose={() => (removing = false)}>
		<p>The library and its books disappear from Almagest. No file is deleted. The same folder brings everything back, with all places.</p>
	</Confirm>
{/if}

<style>
	.card, form {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-4);
		overflow-wrap: anywhere;
	}

	.card {
		padding: var(--space-4) min(1.25rem, 4vw);
		border: 1px solid var(--border-subtle);
		border-radius: var(--radius-lg);
		background: var(--surface-glass);
	}

	h2, p {
		margin: 0;
	}

	h2 { font-size: var(--text-heading); }
	.muted { color: var(--text-muted); font-size: var(--text-label); }

	.folder {
		display: grid;
		gap: var(--space-2);
		padding-top: var(--space-3);
		border-top: 1px solid var(--border-subtle);
	}

	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}

	.sorting { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2); }
	select {
		min-height: var(--tap-min);
		max-width: 100%;
		padding: var(--space-1) var(--space-2);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-md);
		background: var(--surface);
		color: var(--text);
		font: inherit;
	}
</style>
