<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { load } from '#lib/api/loader.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import type { CreatedCredential, CredentialItem, Operations } from '#lib/api/types.js';
	import Card from '#lib/settings/Card.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Confirm from '#lib/ui/Confirm.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import Secret from '#lib/ui/Secret.svelte';
	import Tag from '#lib/ui/Tag.svelte';
	import { date, dateTime } from '#lib/ui/words.js';

	type Right = CredentialItem['rights'][number];
	const rightsInfo = [
		{ right: 'look', name: 'Look', detail: 'The library, covers and search.' },
		{ right: 'read', name: 'Read', detail: 'Also the books themselves and your places in them.' },
		{ right: 'scan', name: 'Scan', detail: 'Start scans for new books.' }
	] as const;
	// It is not inside the command below, because the secret scan would take the whole line for a real key.
	const example = 'alm_key_REPLACE_ME';
	const keys = load((signal) => ask('listCredentials', {}, signal));
	const items = $derived(keys.data?.items.filter(({ kind }) => kind === 'api_key' || kind === 'scan_token'));
	let origin = $state('');
	let insecure = $state(false);
	let now = $state(Date.now());
	let adding = $state(false);
	let busy = $state(false);
	let name = $state('');
	let rights = $state<Right[]>([]);
	let expiry = $state<NonNullable<Operations['createCredential']['body']['expiresInDays']> | null>(365);
	let issued = $state.raw<CreatedCredential>();
	let renewed: CreatedCredential | undefined;
	let selected = $state.raw<{ item: CredentialItem; action: 'Renew' | 'Delete' }>();
	let problem = $state.raw<unknown>();
	let field: ReturnType<typeof Field> | undefined = $state();
	let newButton: ReturnType<typeof Button> | undefined = $state();

	onMount(() => {
		origin = location.origin;
		insecure = location.protocol === 'http:';
		const timer = setInterval(() => (now = Date.now()), 30_000);
		return () => clearInterval(timer);
	});

	function hasEnded({ expiresAt }: CredentialItem) {
		return !!expiresAt && Date.parse(expiresAt) <= now;
	}

	async function openForm() {
		adding = true;
		problem = undefined;
		await tick();
		field?.focus();
	}

	function resetForm() {
		adding = false;
		name = '';
		rights = [];
		expiry = 365;
		problem = undefined;
	}

	async function closeForm() {
		resetForm();
		await tick();
		newButton?.focus();
	}

	async function create(event: SubmitEvent) {
		event.preventDefault();

		if (busy || issued) return;

		busy = true;
		problem = undefined;

		try {
			issued = await ask('createCredential', { body: { kind: 'api_key', label: name, rights, expiresInDays: expiry } });
			resetForm();
			void keys.run();
		} catch (error) {
			problem = error;
		} finally {
			busy = false;
		}
	}

	async function confirm() {
		if (!selected) return;

		const path = { id: selected.item.id };

		if (selected.action === 'Renew') {
			const answer = await ask('renewCredential', { path });

			// A modal holds focus until it closes. Mount the secret after that.
			if (selected) {
				renewed = answer;
			} else {
				issued = answer;
			}
		} else {
			await ask('deleteCredential', { path });
		}

		void keys.run();
	}

	function closeConfirm() {
		selected = undefined;

		if (renewed) {
			issued = renewed;
			renewed = undefined;
		}
	}

	async function done() {
		issued = undefined;
		await tick();
		newButton?.focus();
	}
</script>

<Page title="API keys">
	{#snippet lead()}Give a program a key that can do only what you allow.{/snippet}
	{#snippet actions()}<Button kind="primary" bind:this={newButton} busy={busy || !!issued || adding} expanded={adding} onclick={openForm}>New key</Button>{/snippet}
	{#if insecure}
		<Notice kind="warning">This page has no HTTPS. An API key is sent with every request without protection. Use HTTPS or a VPN.</Notice>
	{/if}
	{#if adding}
		<Card>
			<form method="post" onsubmit={create}>
				<Field label="Name" name="label" autocomplete="off" bind:value={name} bind:this={field} required />
				<fieldset>
					<legend>Rights</legend>
					{#each rightsInfo as { right, name: label, detail } (right)}
						{#if right !== 'scan' || session.isOwner}
							<label><input type="checkbox" value={right} bind:group={rights} /> <span><strong>{label}</strong> {detail}</span></label>
						{/if}
					{/each}
				</fieldset>
				<div class="row"><label for="key-end">End</label> <select id="key-end" bind:value={expiry}>
					<option value={30}>30 days</option>
					<option value={90}>90 days</option>
					<option value={365}>1 year</option>
					<option value={null}>No end</option>
				</select></div>
				{#if problem}<Notice kind="danger">{explain(problem)}</Notice>{/if}
				<div class="row"><Button kind="primary" type="submit" {busy}>Make key</Button><Button busy={busy} onclick={closeForm}>Cancel</Button></div>
			</form>
		</Card>
	{/if}
	{#if issued}
		<Card><Secret label={'API key for ' + issued.credential.label} secret={issued.token} ondone={done} /></Card>
	{/if}
	<Card>
		{#if keys.problem}
			<Notice kind="danger">{explain(keys.problem)}
				{#snippet action()}<Button busy={keys.busy} onclick={() => keys.run()}>Try again</Button>{/snippet}
			</Notice>
		{:else if !items}<Loading />{/if}
		{#if items}
			{#each items as item (item.id)}
				<section class="key row-line" aria-label={item.label}>
					<div class="about">
						<strong>{item.label}</strong>
						<div class="row">
							{#if item.kind === 'scan_token'}<Tag>Scan token (old kind)</Tag>{/if}
							{#each rightsInfo.filter(({ right }) => item.rights.includes(right) || (right === 'scan' && item.kind === 'scan_token')) as right (right.right)}
								<Tag tone="blue">{right.name}</Tag>
							{/each}
							<Tag tone={hasEnded(item) || !item.expiresAt ? 'warning' : 'plain'}>{item.expiresAt ? (hasEnded(item) ? 'Ended ' : 'Ends ') + date(item.expiresAt) : 'No end'}</Tag>
							<span class="muted">{item.lastUsedAt ? 'Last used ' + dateTime(item.lastUsedAt) : 'Never used'}</span>
						</div>
						{#if item.kind === 'api_key'}<code class="muted" aria-hidden="true">alm_key_&bull;&bull;&bull;&bull;&bull;&bull;&bull;&bull;&bull;&bull;&bull;&bull;</code>{/if}
					</div>
					<div class="row">
						{#if item.kind === 'api_key'}
							<Button busy={!!issued || busy} onclick={() => (selected = { item, action: 'Renew' })}>Renew<span class="only-heard"> {item.label}</span></Button>
						{/if}
						<Button kind="danger" {busy} onclick={() => (selected = { item, action: 'Delete' })}>Delete<span class="only-heard"> {item.label}</span></Button>
					</div>
				</section>
			{:else}
				<p>No API keys yet.</p>
			{/each}
		{/if}
	</Card>
	<Card>
		<h2>How a program uses it</h2>
		{#if origin}<pre><code>curl -H "Authorization: Bearer {example}" "{origin}/api/v1/books"</code></pre>{/if}
		<p class="muted">The key goes into this header, never into the address. Addresses end up in logs.</p>
	</Card>
</Page>

{#if selected}
	<Confirm title={selected.action + ' ' + selected.item.label + '?'} action={selected.action} danger={selected.action === 'Delete'} onconfirm={confirm} onclose={closeConfirm}>
		<p>{selected.action === 'Renew' ? 'The old key stops at once.' : 'Programs can no longer use this key.'}</p>
	</Confirm>
{/if}

<style>
	form { display: grid; gap: var(--space-3); min-width: 0; }
	fieldset { min-width: 0; margin: 0; padding: 0; border: 0; }
	legend { padding: 0; font-weight: 600; }
	label, .row { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
	label { min-height: var(--tap-min); }
	label span { flex: 1 1 8rem; }
	input { flex: none; width: 1.15rem; height: 1.15rem; margin: 0; accent-color: var(--accent); }
	.key { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space-3); }
	.about { display: grid; flex: 1 1 16rem; gap: var(--space-2); min-width: 0; }
	.muted { color: var(--text-muted); font-size: var(--text-label); }
</style>
