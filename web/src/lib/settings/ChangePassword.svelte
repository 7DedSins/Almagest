<script lang="ts">
	import { tick } from 'svelte';
	import { Problem } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { session } from '#lib/api/session.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Notice from '#lib/ui/Notice.svelte';

	let oldPassword = $state('');
	let newPassword = $state('');
	let again = $state('');
	let busy = $state(false);
	let changed = $state(false);
	let error = $state('');
	// The field with the mistake: 'old', 'new' or 'again'. Empty when it belongs to none.
	let errorAt = $state('');
	let fields = $state<Record<string, ReturnType<typeof Field> | undefined>>({});

	async function show(text: string, at: string) {
		error = text;
		errorAt = at;
		// The mistake must be on the page before the focus moves.
		await tick();
		fields[at]?.focus();
	}

	async function submit(event: SubmitEvent) {
		event.preventDefault();

		if (busy) {
			return;
		}

		changed = false;

		if (newPassword !== again) {
			await show('The two passwords are not the same.', 'again');
			return;
		}

		busy = true;
		error = '';

		try {
			await session.changePassword(oldPassword, newPassword);
			oldPassword = '';
			newPassword = '';
			again = '';
			changed = true;
		} catch (problem) {
			const kind = problem instanceof Problem ? problem.kind : undefined;

			if (kind === 'wrong-password') {
				await show('The old password is wrong.', 'old');
			} else {
				await show(explain(problem), kind === 'bad-password' ? 'new' : '');
			}
		} finally {
			busy = false;
		}
	}
</script>

<form method="post" onsubmit={submit}>
	<!-- Invisible. It tells a password manager for which account the new password is. -->
	<input type="text" name="username" autocomplete="username" value={session.user?.username ?? ''} hidden tabindex="-1" />
	<Field label="Old password" name="old" type="password" autocomplete="current-password" bind:value={oldPassword} bind:this={fields.old} error={errorAt === 'old' ? error : undefined} required />
	<Field label="New password" name="new" type="password" autocomplete="new-password" hint="At least 8 characters." bind:value={newPassword} bind:this={fields.new} error={errorAt === 'new' ? error : undefined} required />
	<Field label="New password again" name="again" type="password" autocomplete="new-password" bind:value={again} bind:this={fields.again} error={errorAt === 'again' ? error : undefined} required />
	{#if error && !errorAt}
		<Notice kind="danger">{error}</Notice>
	{/if}
	<div>
		<Button kind="primary" type="submit" {busy}>Change password</Button>
		<div role="status">
			{#if changed}
				<p>Your password is changed. All other browsers are signed out. Apps stay signed in.</p>
			{/if}
		</div>
	</div>
</form>

<style>
	form {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		width: 100%;
		max-width: 28rem;
	}

	p {
		margin: var(--space-3) 0 0;
	}
</style>
