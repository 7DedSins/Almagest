<script lang="ts">
	import { ask, Problem } from '#lib/api/client.js';
	import type { CredentialItem } from '#lib/api/types.js';
	import Button from '#lib/ui/Button.svelte';
	import Confirm from '#lib/ui/Confirm.svelte';
	import { date, dateTime } from '#lib/ui/words.js';

	let { items, onchange }: { items: CredentialItem[]; onchange: () => void } = $props();

	const kinds = { session: 'Browser', app_token: 'App', scan_token: 'Scan token', app_password: 'App password', api_key: 'API key' };
	// The device for which the question is open.
	let selected = $state.raw<CredentialItem>();

	// End the selected device and refresh the list.
	async function end() {
		try {
			await ask('deleteCredential', { path: { id: selected?.id ?? '' } });
		} catch (problem) {
			// When another browser was faster, the sign-in is over already, and that was the wish.
			if (!(problem instanceof Problem) || problem.kind !== 'not-found') {
				throw problem;
			}
		}

		onchange();
	}
</script>

{#if items.length}
	<ul role="list">
		{#each items as item (item.id)}
			<li>
				<div class="details">
					<strong>{item.label}</strong>
					<p>{kinds[item.kind]}{item.current ? ' · This browser' : ''}</p>
					<p>
						{#if item.lastUsedAt}
							Last used <time datetime={item.lastUsedAt}>{dateTime(item.lastUsedAt)}</time>
						{:else}
							Never used
						{/if}
					</p>
					<p>Since <time datetime={item.createdAt}>{date(item.createdAt)}</time></p>
					{#if item.kind === 'api_key' && item.expiresAt}
						<p>{Date.parse(item.expiresAt) <= Date.now() ? 'Expired' : 'Expires'} <time datetime={item.expiresAt}>{dateTime(item.expiresAt)}</time></p>
					{/if}
				</div>
				{#if !item.current}
					<Button onclick={() => (selected = item)}>End<span class="only-heard"> {item.label}</span></Button>
				{/if}
			</li>
		{/each}
	</ul>
{:else}
	<p>No devices yet.</p>
{/if}

{#if selected}
	<Confirm title={`Sign out ${selected.label}?`} action="End" onconfirm={end} onclose={() => (selected = undefined)}>
		{#if selected.kind === 'scan_token'}
			<p>Programs with this token can no longer start scans.</p>
		{:else if selected.kind === 'api_key'}
			<p>Programs can no longer use this API key.</p>
		{:else if selected.kind === 'app_password'}
			<p>The app can no longer open your library.</p>
		{:else}
			<p>This device must sign in again.</p>
		{/if}
	</Confirm>
{/if}

<style>
	ul {
		display: grid;
		gap: var(--space-2);
		width: 100%;
		margin: 0;
		padding: 0;
		list-style: none;
	}

	li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-3);
		padding: var(--space-3);
		border: 1px solid var(--border);
		border-radius: var(--radius-md);
		overflow-wrap: anywhere;
	}

	.details {
		min-width: 0;
	}

	p {
		margin: 0;
		color: var(--text-muted);
	}
</style>
