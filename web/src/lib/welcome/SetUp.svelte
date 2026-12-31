<script lang="ts">
	import { tick } from 'svelte';
	import { Problem } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { session } from '#lib/api/session.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';

	let code = $state('');
	let username = $state('');
	let password = $state('');
	let again = $state('');
	let busy = $state(false);
	let error = $state('');
	// Where the mistake is, for example 'code'. Empty when it belongs to no field.
	let errorAt = $state('');
	// bind:this below puts each field in here, so that the one with the mistake can get the focus.
	let fields = $state<Record<string, ReturnType<typeof Field> | undefined>>({});
	const fieldOf: Record<string, string> = { 'wrong-code': 'code', 'bad-username': 'username', 'bad-password': 'password' };
	let command: HTMLElement | undefined = $state();

	function selectCommand() {
		const selection = window.getSelection();

		if (command && selection) {
			selection.selectAllChildren(command);
		}
	}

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
			await session.setUp(code.trim(), username, password);
		} catch (problem) {
			await show(explain(problem), problem instanceof Problem ? (fieldOf[problem.kind] ?? '') : '');
		} finally {
			busy = false;
		}
	}
</script>

<div class="setup">
	<Page title="Welcome">
		{#snippet lead()}Make the first account of this Almagest. It owns the server.{/snippet}
		<div class="steps">
			<div class="step">
				<p>Run this command on the computer where Almagest runs. It prints a code.</p>
				<code class="command" bind:this={command}>docker compose exec almagest /almagest setup</code>
				<div><Button onclick={selectCommand}>Select command</Button></div>
				<p class="hint">Without Compose: docker exec, then the name of the container, then /almagest setup</p>
			</div>

			<form class="step" method="post" onsubmit={submit}>
				<Field label="Code" name="code" autocomplete="off" bind:value={code} bind:this={fields.code} error={errorAt === 'code' ? error : undefined} required />
				<Field label="User name" name="username" autocomplete="username" bind:value={username} bind:this={fields.username} error={errorAt === 'username' ? error : undefined} required />
				<Field label="Password" name="password" type="password" autocomplete="new-password" bind:value={password} bind:this={fields.password} error={errorAt === 'password' ? error : undefined} required />
				<Field label="Password again" name="again" type="password" autocomplete="new-password" bind:value={again} bind:this={fields.again} error={errorAt === 'again' ? error : undefined} required />
				{#if error && !errorAt}
					<Notice kind="danger">{error}</Notice>
				{/if}
				<div><Button kind="primary" type="submit" {busy}>Make my account</Button></div>
			</form>
		</div>
	</Page>
</div>

<style>
	.setup {
		width: 100%;
		min-width: 0;
	}

	.steps, .step {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
	}

	.steps {
		gap: var(--space-5);
	}

	p {
		margin: 0;
	}

	.command {
		padding: var(--space-3);
		border-radius: var(--radius-md);
		background: var(--surface-raised);
		overflow-wrap: anywhere;
		user-select: all;
	}

	.hint {
		color: var(--text-muted);
		font-size: var(--text-label);
	}
</style>
