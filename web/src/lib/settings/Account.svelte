<script lang="ts">
	import { tick } from 'svelte';
	import { page } from '$app/state';
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { session } from '#lib/api/session.svelte.js';
	import ChangePassword from './ChangePassword.svelte';
	import Card from './Card.svelte';
	import Setting from './Setting.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';

	let { index = false }: { index?: boolean } = $props();

	let password = $state(false);
	let editing = $state(false);
	let email = $state('');
	let field: ReturnType<typeof Field> | undefined = $state();
	let emailButton: ReturnType<typeof Button> | undefined = $state();
	let saving = $state(false);
	let signingOut = $state(false);
	let problem = $state.raw<unknown>();
	let signOutFailed = $state(false);

	$effect(() => {
		if (page.url.hash === '#password') {
			password = true;
		}
	});

	async function editEmail() {
		email = session.user?.email ?? '';
		problem = undefined;
		editing = true;
		await tick();
		field?.focus();
	}

	async function closeEmail() {
		editing = false;
		await tick();
		emailButton?.focus();
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();

		if (saving) return;

		saving = true;
		problem = undefined;

		try {
			const answer = await ask('changeEmail', { body: { email } });
			session.user = answer.user;
			await closeEmail();
		} catch (error) {
			problem = error;
		} finally {
			saving = false;
		}
	}

	async function signOut() {
		signingOut = true;
		signOutFailed = false;

		try {
			await session.signOut();
		} catch {
			signOutFailed = true;
		} finally {
			signingOut = false;
		}
	}
</script>

<Page title="Account" browserTitle={index ? 'Settings' : 'Account'}>
	{#snippet lead()}Manage your own account on this server.{/snippet}
	<Card>
		<Setting name="User name" description="This is the name you use to sign in."><strong>{session.user?.username}</strong></Setting>
		<Setting name="Email" description="Only you see it. Almagest sends no mail.">
			{#if session.user?.email}<p>{session.user.email}</p>{/if}
			<Button bind:this={emailButton} expanded={editing} busy={editing} onclick={editEmail}>Change<span class="only-heard"> email</span></Button>
		</Setting>
		{#if editing}
			<form method="post" onsubmit={save}>
				<Field label="Email" name="email" type="email" autocomplete="email" bind:this={field} bind:value={email} />
				{#if problem}<Notice kind="danger">{explain(problem)}</Notice>{/if}
				<div><Button type="submit" busy={saving}>Save email</Button> <Button busy={saving} onclick={closeEmail}>Cancel</Button></div>
			</form>
		{/if}
		<div id="password" class="row-line">
			<Setting name="Password" description="Changing your password signs out all other browsers.">
				<Button expanded={password} onclick={() => (password = !password)}>{password ? 'Close' : 'Change'}<span class="only-heard"> password form</span></Button>
			</Setting>
			{#if password}<ChangePassword />{/if}
		</div>
		<Setting name="Sign out" description="This ends your sign-in in this browser.">
			<Button busy={signingOut} onclick={signOut}>Sign out</Button>
		</Setting>
		{#if signOutFailed}<Notice kind="danger">You are still signed in, because Almagest did not answer. Try again.</Notice>{/if}
	</Card>
</Page>

<style>
	#password { display: grid; gap: var(--space-3); }
	form { display: grid; gap: var(--space-3); }
</style>
