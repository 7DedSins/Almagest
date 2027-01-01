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
	import Confirm from '#lib/ui/Confirm.svelte';
	import Setting from '#lib/settings/Setting.svelte';
	import { count, size } from '#lib/ui/words.js';

	const storage = load((signal) => session.isOwner ? ask('getStorage', {}, signal) : Promise.resolve(undefined));
	let confirming = $state(false);

	async function clear() {
		storage.data = await ask('clearCopies');
		await storage.run();
	}
</script>

{#if session.isOwner}
	<Page title="Storage and copies">
		{#snippet lead()}See how much disk space Almagest uses.{/snippet}
		{#if storage.problem}
			<Notice kind="danger">{explain(storage.problem)}
				{#snippet action()}<Button busy={storage.busy} onclick={() => storage.run()}>Try again</Button>{/snippet}
			</Notice>
		{:else if !storage.data}
			<Loading />
		{/if}
		{#if storage.data}
			<Card>
				<Setting name="Copies" description="A book with a copy opens at once. Almagest deletes the oldest copies by itself when it needs the room.">
					<strong>{count(storage.data.copies.count, 'copy', 'copies')}, {size(storage.data.copies.bytes)} of {size(storage.data.copies.maxBytes)}</strong>
					{#if storage.data.copies.count}<Button kind="danger" onclick={() => (confirming = true)}>Delete all copies</Button>{/if}
				</Setting>
				{#if storage.data.copies.maxBytes > 0}
					<progress aria-label="Space used by copies" max={storage.data.copies.maxBytes} value={storage.data.copies.bytes}></progress>
				{/if}
				<Setting name="Covers" description="These are the pictures saved during a scan."><strong>{size(storage.data.covers.bytes)}</strong></Setting>
				<Setting name="Database" description="This keeps your library list, accounts and reading places."><strong>{size(storage.data.database.bytes)}</strong></Setting>
				<Setting name="Free space" description={'Almagest tries to leave at least ' + size(storage.data.minFree) + ' free for new copies.'}>
					<strong>{storage.data.free === null ? 'Could not be measured' : size(storage.data.free)}</strong>
				</Setting>
			</Card>
		{/if}
		{#if confirming}
			<Confirm title="Delete all copies?" action="Delete all copies" danger onconfirm={clear} onclose={() => (confirming = false)}>
				<p>Your books and your places stay. The next time a book is opened, it is fetched again.</p>
			</Confirm>
		{/if}
	</Page>
{:else}
	<NotFound />
{/if}

<style>
	progress { width: 100%; height: 0.5rem; accent-color: var(--accent); }
</style>
