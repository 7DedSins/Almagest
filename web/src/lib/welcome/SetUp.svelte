<script lang="ts">
	import { tick } from 'svelte';
	import { Problem } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { session } from '#lib/api/session.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import StepDots from './StepDots.svelte';

	let username = $state('');
	let email = $state('');
	let password = $state('');
	let again = $state('');
	let busy = $state(false);
	let error = $state('');
	// Where the mistake is, for example 'email'. Empty when it belongs to no field.
	let errorAt = $state('');
	// bind:this below puts each field in here, so that the one with the mistake can get the focus.
	let fields = $state<Record<string, ReturnType<typeof Field> | undefined>>({});
	const fieldOf: Record<string, string> = { 'bad-username': 'username', 'bad-email': 'email', 'bad-password': 'password' };
	async function show(text: string, field: string) {
		error = text;
		errorAt = field;
		// The words must be on the page before the focus moves. Otherwise a screen reader does not read them.
		await tick();
		fields[field]?.focus();
	}

	async function submit(event: SubmitEvent) {
		event.preventDefault();

		if (busy) {
			return;
		}

		if (password !== again) {
			await show('The two passwords are not the same.', 'again');
			return;
		}

		busy = true;
		error = '';
		errorAt = '';

		try {
			// When it works, the frame shows the library in place of this page.
			await session.setUp(username, email, password);
		} catch (problem) {
			await show(explain(problem), problem instanceof Problem ? (fieldOf[problem.kind] ?? '') : '');
		} finally {
			busy = false;
		}
	}
</script>

<div class="setup">
	<Page title="Almagest">
		{#snippet lead()}Make your account. It owns this library.{/snippet}
		<form class="step" method="post" onsubmit={submit}>
			<Field label="User name" name="username" autocomplete="username" bind:value={username} bind:this={fields.username} error={errorAt === 'username' ? error : undefined} required />
			<Field label="Email" name="email" type="email" autocomplete="email" hint="Optional. Almagest never sends mail." bind:value={email} bind:this={fields.email} error={errorAt === 'email' ? error : undefined} />
			<Field label="Password" name="password" type="password" autocomplete="new-password" bind:value={password} bind:this={fields.password} error={errorAt === 'password' ? error : undefined} required />
			<Field label="Password again" name="again" type="password" autocomplete="new-password" bind:value={again} bind:this={fields.again} error={errorAt === 'again' ? error : undefined} required />
			{#if error && !errorAt}
				<Notice kind="danger">{error}</Notice>
			{/if}
			<Button kind="primary" type="submit" {busy}>Go on</Button>
			<StepDots step={1} />
		</form>
	</Page>
</div>

<style>
	.setup {
		--field-fill: var(--surface-glass);
		--button-primary-fill: linear-gradient(var(--primary-top), var(--primary-bottom));
		--button-primary-shadow: 0 0 34px var(--glow-warm);
		width: 100%;
		min-width: 0;
	}

	.setup :global(header) { text-align: center; }
	.setup :global(h1) { font-size: clamp(2rem, 12vw, 3.2rem); }

	.step {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
	}
</style>
