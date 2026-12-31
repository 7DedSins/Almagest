<script lang="ts">
	import { tick } from 'svelte';
	import { ask, Problem } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { load } from '#lib/api/loader.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import type { NewAccount } from '#lib/api/types.js';
	import ReaderList from '#lib/settings/ReaderList.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import NotFound from '#lib/ui/NotFound.svelte';
	import Page from '#lib/ui/Page.svelte';
	import Secret from '#lib/ui/Secret.svelte';

	const readers = load((signal) => session.isOwner ? ask('listUsers', {}, signal) : Promise.resolve(undefined));
	let username = $state('');
	let field: ReturnType<typeof Field> | undefined = $state();
	let error = $state('');
	let problem = $state.raw<unknown>();
	let busy = $state(false);
	let issued = $state.raw<NewAccount>();

	async function add(event: SubmitEvent) {
		event.preventDefault();

		if (busy || issued) {
			return;
		}

		busy = true;
		error = '';
		problem = undefined;

		try {
			issued = await ask('addReader', { body: { username } });
			username = '';
			void readers.run();
		} catch (failure) {
			if (failure instanceof Problem && (failure.kind === 'bad-username' || failure.kind === 'username-used')) {
				error = explain(failure);
				// The field must have its error text before a screen reader reads it.
				await tick();
				field?.focus();
			} else {
				problem = failure;
			}
		} finally {
			busy = false;
		}
	}

	function done() {
		issued = undefined;
		field?.focus();
	}
</script>

{#if session.isOwner}
	<Page title="Readers">
		{#snippet lead()}Every reader has an own password and own places in the books. All readers see all libraries.{/snippet}
		<div class="readers">
			<form method="post" onsubmit={add}>
				<Field label="User name" name="username" autocomplete="off" bind:value={username} bind:this={field} {error} required />
				{#if problem}
					<Notice kind="danger">{explain(problem)}</Notice>
				{/if}
				<div><Button kind="primary" type="submit" busy={busy || !!issued}>Add reader</Button></div>
			</form>
			{#if issued}
				<Secret label={'The password of ' + issued.user.username} secret={issued.password} ondone={done} />
				<p>Give this password to {issued.user.username}. After signing in, {issued.user.username} can choose an own one.</p>
			{/if}

			{#if readers.problem}
				<Notice kind="danger">
					{explain(readers.problem)}
					{#snippet action()}
						<Button busy={readers.busy} onclick={() => readers.run()}>Try again</Button>
					{/snippet}
				</Notice>
			{:else if !readers.data}
				<Loading />
			{/if}

			<!-- A reload keeps the list mounted so a new password stays visible until it is saved. -->
			{#if readers.data}
				<ReaderList items={readers.data.items} onchange={() => readers.run()} />
			{/if}
		</div>
	</Page>
{:else}
	<NotFound />
{/if}

<style>
	.readers, form {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		overflow-wrap: anywhere;
	}

	form {
		max-width: 28rem;
	}

	p {
		margin: 0;
	}
</style>
