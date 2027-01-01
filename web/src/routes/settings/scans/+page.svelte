<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { live } from '#lib/api/live.svelte.js';
	import { load } from '#lib/api/loader.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import ScanProgress from '#lib/library/ScanProgress.svelte';
	import { outcome } from '#lib/library/runs.js';
	import Card from '#lib/settings/Card.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import NotFound from '#lib/ui/NotFound.svelte';
	import Page from '#lib/ui/Page.svelte';
	import { count, dateTime } from '#lib/ui/words.js';

	const scans = load((signal) => session.isOwner ? ask('listScans', {}, signal) : Promise.resolve(undefined));
	let starting = $state(false);
	let problem = $state.raw<unknown>();

	function libraryOf(folderId: string) {
		return libraries.list?.find(({ sources }) => sources.some(({ id }) => id === folderId))?.name;
	}

	async function start(id: string) {
		starting = true;
		problem = undefined;

		try {
			await ask('startScan', { body: { id } });
			await Promise.all([scans.run(), libraries.refresh()]);
		} catch (error) {
			problem = error;
		} finally {
			starting = false;
		}
	}
</script>

{#if session.isOwner}
	<Page title="Scans">
		{#snippet lead()}Scan your folders and see what has changed.{/snippet}
		<Card>
			<h2>Scan libraries</h2>
			{#if live.scan}
				{#if libraries.nameOf(live.scan.libraryId)}<p>{libraries.nameOf(live.scan.libraryId)}</p>{/if}
				{#key live.scan.folderId}<ScanProgress scan={live.scan} />{/key}
			{:else if libraries.list?.length}
				<div><Button kind="primary" busy={starting} onclick={() => start('')}>Scan all</Button></div>
			{/if}
			{#each libraries.list ?? [] as library (library.id)}
				<div class="scan-row row-line">
					<div>
						<strong>{library.name}</strong>
						{#if library.unread && library.readableFiles !== undefined}
							<p>{count(Math.max(0, library.readableFiles - library.unread))} of {count(library.readableFiles)} books read</p>
						{/if}
					</div>
					{#if !live.scan}<Button busy={starting} onclick={() => start(library.id)}>Scan<span class="only-heard"> {library.name}</span></Button>{/if}
				</div>
			{/each}
			{#if libraries.list?.length === 0}<p>Add a library before starting a scan.</p>{/if}
			{#if problem}<Notice kind="danger">{explain(problem)}</Notice>{/if}
			{#if libraries.problem}
				<Notice kind="danger">{explain(libraries.problem)}
					{#snippet action()}<Button busy={libraries.busy} onclick={() => libraries.refresh()}>Try libraries again</Button>{/snippet}
				</Notice>
			{/if}
		</Card>
		<Card>
			<h2>Last scans</h2>
			{#if scans.problem}
				<Notice kind="danger">{explain(scans.problem)}
					{#snippet action()}<Button busy={scans.busy} onclick={() => scans.run()}>Try again</Button>{/snippet}
				</Notice>
			{:else if !scans.data}
				<Loading />
			{/if}
			{#if scans.data?.items.length}
				<ul role="list">
					{#each scans.data.items as run (run.id)}
						<li class="row-line">
							<strong>{libraryOf(run.folderId) ?? 'Library unavailable'}</strong>
							<p class="muted"><time datetime={run.startedAt}>{dateTime(run.startedAt)}</time></p>
							<p>{count(run.new)} new, {count(run.changed)} changed, {count(run.lost)} lost.</p>
							<p>{outcome(run, !run.finishedAt && run.folderId === live.scan?.folderId)}</p>
						</li>
					{/each}
				</ul>
			{:else if scans.data}
				<p>No scans yet.</p>
			{/if}
		</Card>
	</Page>
{:else}
	<NotFound />
{/if}

<style>
	.scan-row { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-3); }
	ul { display: grid; gap: var(--space-3); margin: 0; padding: 0; list-style: none; }
	.muted { color: var(--text-muted); font-size: var(--text-label); }
</style>
