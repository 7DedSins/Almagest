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
	import { count, dateTime } from '#lib/ui/words.js';
	import { outcome, storageWords, waitingRun } from './runs';
	import ScanProgress from './ScanProgress.svelte';

	// One library as its owner sees it: where it is, how its storage is, and what can be done.
	let { library, runs, onchange }: { library: Library; runs: ScanRun[]; onchange?: () => void } = $props();

	const headingId = $props.id();
	const folders = $derived(library.sources.map((source) => ({ source, waiting: waitingRun(runs, source.id) })));
	const history = $derived(runs.filter((run) => library.sources.some((source) => source.id === run.folderId)));
	// The newest scan of the folder that is being scanned. Older ones without an end were killed.
	const running = $derived(history.find((run) => run.folderId === live.scan?.folderId));

	let starting = $state(false);
	let problem = $state.raw<unknown>();
	let accepting = $state.raw<ScanRun>();
	let removing = $state(false);
	let renaming = $state(false);
	let saving = $state(false);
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

	async function remove() {
		await ask('removeLibrary', { path: { id: library.id } });
		onchange?.();
	}
</script>

<section class="card" aria-labelledby={headingId}>
	<div>
		<h2 id={headingId}>{library.name}</h2>
		<p>{count(library.books, 'book')}</p>
		{#if library.kind === 'AUDIOBOOK'}
			<p>Audiobooks are not shown yet.</p>
		{/if}
	</div>

	{#each folders as { source, waiting } (source.id)}
		<div class="folder">
			<p><strong>{source.path}</strong></p>
			<p>{storageWords[source.state]}</p>
			{#if source.detail}
				<p>{source.detail}</p>
			{/if}
			{#if source.lastGoodScanAt}
				<p>Last good scan <time datetime={source.lastGoodScanAt}>{dateTime(source.lastGoodScanAt)}</time></p>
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
		<p>This library is in the settings file and can only be changed there.</p>
	{/if}

	<details>
		<summary>Last scans<span class="only-heard"> for {library.name}</span></summary>
		<!-- On a phone the table is wider than the page. With the focus on this box, the arrow keys move it sideways. -->
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div class="history" role="region" aria-label={'Last scans for ' + library.name} tabindex="0">
			<table>
				<thead>
					<tr>
						<th scope="col">Time</th>
						<th scope="col">Result</th>
						<th scope="col">New</th>
						<th scope="col">Changed</th>
						<th scope="col">Gone</th>
					</tr>
				</thead>
				<tbody>
					{#each history as run (run.id)}
						<tr>
							<td><time datetime={run.startedAt}>{dateTime(run.startedAt)}</time></td>
							<td>
								{outcome(run, run === running)}
								{#if run.detail}
									<p class="detail">{run.detail}</p>
								{/if}
							</td>
							<td>{count(run.new)}</td>
							<td>{count(run.changed)}</td>
							<td>{count(run.lost)}</td>
						</tr>
					{:else}
						<tr><td colspan="5">No scans to show yet.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	</details>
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
		padding: var(--space-4);
		border: 1px solid var(--border);
		border-radius: var(--radius-lg);
		background: var(--surface);
	}

	h2, p {
		margin: 0;
	}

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

	summary {
		width: fit-content;
		max-width: 100%;
		min-width: var(--tap-min);
		min-height: var(--tap-min);
		padding: var(--space-2);
		cursor: pointer;
	}

	.history {
		overflow-x: auto;
	}

	table {
		width: 100%;
		border-collapse: collapse;
	}

	th, td {
		padding: var(--space-2);
		border-bottom: 1px solid var(--border-subtle);
		text-align: start;
		vertical-align: top;
	}

	.detail {
		margin-top: var(--space-1);
		color: var(--text-muted);
	}
</style>
