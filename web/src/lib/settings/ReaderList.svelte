<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import type { Account, NewAccount } from '#lib/api/types.js';
	import Button from '#lib/ui/Button.svelte';
	import Confirm from '#lib/ui/Confirm.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Secret from '#lib/ui/Secret.svelte';
	import { date } from '#lib/ui/words.js';

	let { items, onchange }: { items: Account[]; onchange: () => void } = $props();
	const readers = $derived(items.filter((item) => item.role === 'reader'));

	const labels = { password: 'New password', block: 'Block', delete: 'Delete for ever' };
	type Action = keyof typeof labels;

	let pending = $state.raw<{ reader: Account; action: Action }>();
	let issued = $state.raw<NewAccount>();
	let busy = $state(false);
	let problem = $state.raw<unknown>();

	function choose(reader: Account, action: Action) {
		problem = undefined;
		pending = { reader, action };
	}

	async function confirm() {
		if (!pending || busy) {
			return;
		}

		const { reader, action } = pending;
		const path = { id: reader.id };
		busy = true;

		try {
			switch (action) {
				case 'password':
					issued = await ask('newReaderPassword', { path });
					break;
				case 'block':
					await ask('editReader', { path, body: { blocked: true } });
					break;
				case 'delete':
					await ask('deleteReader', { path });
					break;
			}

			onchange();
		} finally {
			busy = false;
		}
	}

	async function letInAgain(reader: Account) {
		busy = true;
		problem = undefined;

		try {
			await ask('editReader', { path: { id: reader.id }, body: { blocked: false } });
			onchange();
		} catch (error) {
			problem = error;
		} finally {
			busy = false;
		}
	}
</script>

<div class="list">
	{#if problem}
		<Notice kind="danger">{explain(problem)}</Notice>
	{/if}

	<!-- The secret takes focus when it appears, so wait until the question is closed. -->
	{#if issued && !pending}
		<Secret label={'The password of ' + issued.user.username} secret={issued.password} ondone={() => (issued = undefined)} />
	{/if}

	{#if readers.length}
		<ul role="list">
			{#each readers as reader (reader.id)}
				<li>
					<div class="details">
						<strong>{reader.username}</strong>
						<p>Since <time datetime={reader.createdAt}>{date(reader.createdAt)}</time></p>
						{#if reader.blocked}
							<p class="blocked"><Icon name="circle-alert" /> Blocked</p>
						{/if}
					</div>
					<div class="actions">
						<Button busy={busy || !!issued} onclick={() => choose(reader, 'password')}>
							<span>New password</span><span class="only-heard"> for {reader.username}</span>
						</Button>
						{#if reader.blocked}
							<Button busy={busy || !!issued} onclick={() => letInAgain(reader)}>
								<span>Let in again</span><span class="only-heard"> {reader.username}</span>
							</Button>
							<Button kind="danger" busy={busy || !!issued} onclick={() => choose(reader, 'delete')}>
								<span>Delete for ever</span><span class="only-heard"> {reader.username}</span>
							</Button>
						{:else}
							<Button busy={busy || !!issued} onclick={() => choose(reader, 'block')}>
								<span>Block</span><span class="only-heard"> {reader.username}</span>
							</Button>
						{/if}
					</div>
				</li>
			{/each}
		</ul>
	{:else}
		<p>No other readers yet.</p>
	{/if}
</div>

{#if pending}
	<Confirm title={labels[pending.action] + (pending.action === 'password' ? ' for ' : ' ') + pending.reader.username + '?'} action={labels[pending.action]} danger={pending.action === 'delete'} onconfirm={confirm} onclose={() => (pending = undefined)}>
		{#if pending.action === 'password'}
			<p>This signs {pending.reader.username} out on all devices.</p>
		{:else if pending.action === 'block'}
			<p>{pending.reader.username} cannot sign in any more, and all devices are signed out at once. All places in the books stay. You can undo this.</p>
		{:else}
			<p>This deletes the account of {pending.reader.username} and all places in the books. It cannot be undone.</p>
		{/if}
	</Confirm>
{/if}

<style>
	.list, ul {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
	}

	ul {
		margin: 0;
		padding: 0;
		list-style: none;
	}

	li {
		display: grid;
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

	.blocked, .actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
</style>
