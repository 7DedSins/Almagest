<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { load } from '#lib/api/loader.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import Card from '#lib/settings/Card.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import NotFound from '#lib/ui/NotFound.svelte';
	import Page from '#lib/ui/Page.svelte';
	import { dateTime, size } from '#lib/ui/words.js';

	const backups = load((signal) => session.isOwner ? ask('listBackups', {}, signal) : Promise.resolve(undefined));
	let busy = $state(false);
	let problem = $state.raw<unknown>();

	async function makeBackup() {
		busy = true;
		problem = undefined;

		try {
			backups.data = await ask('makeBackup');
			await backups.run();
		} catch (error) {
			problem = error;
		} finally {
			busy = false;
		}
	}
</script>

{#if session.isOwner}
	<Page title="Backups">
		{#snippet lead()}Save a copy of the database with the accounts and reading places.{/snippet}
		{#if backups.problem}
			<Notice kind="danger">{explain(backups.problem)}
				{#snippet action()}<Button busy={backups.busy} onclick={() => backups.run()}>Try again</Button>{/snippet}
			</Notice>
		{:else if !backups.data}
			<Loading />
		{/if}
		{#if backups.data}
			<Card>
				<h2>Database backups</h2>
				<p class="muted">{backups.data.daily ? 'Almagest makes one each day and keeps the newest ' + backups.data.keep + '.' : 'Daily backups are off. You can make one by hand.'}</p>
				<div><Button kind="primary" {busy} onclick={makeBackup}>Make a backup now</Button></div>
				{#if problem}<Notice kind="danger">{explain(problem)}</Notice>{/if}
				{#if backups.data.items.length}
					<ul role="list">
						{#each backups.data.items as item (item.createdAt)}
							<li class="row-line"><time datetime={item.createdAt}>{dateTime(item.createdAt)}</time> <span class="muted">{size(item.bytes)}</span></li>
						{/each}
					</ul>
				{:else}
					<p>No backups yet.</p>
				{/if}
			</Card>
		{/if}
		<Card>
			<h2>Restore a backup</h2>
			<p class="muted">Replace the example file name with the backup you want to restore. Restoring ends all sign-ins.</p>
			<pre><code>docker compose stop
docker compose run --rm almagest restore /data/backups/almagest-20270101T020000.000Z.db
docker compose up -d</code></pre>
		</Card>
	</Page>
{:else}
	<NotFound />
{/if}

<style>
	ul { display: grid; gap: var(--space-3); margin: 0; padding: 0; list-style: none; }
	li { display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--space-1) var(--space-4); }
	.muted { color: var(--text-muted); font-size: var(--text-label); }
</style>
