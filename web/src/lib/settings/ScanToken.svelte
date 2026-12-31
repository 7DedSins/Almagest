<script lang="ts">
	import { tick } from 'svelte';
	import { ask, Problem } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import type { CreatedCredential } from '#lib/api/types.js';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Secret from '#lib/ui/Secret.svelte';

	// Makes a token for a program, for example the one that brings new books. onchange is for the list of devices, where the token stands afterwards.
	let { onchange }: { onchange: () => void } = $props();

	let name = $state('');
	let field: ReturnType<typeof Field> | undefined = $state();
	let problem = $state.raw<unknown>();
	let busy = $state(false);
	let made = $state.raw<CreatedCredential>();
	const atName = $derived(problem instanceof Problem && problem.kind === 'bad-label');

	async function make(event: SubmitEvent) {
		event.preventDefault();

		if (busy || made) {
			return;
		}

		busy = true;
		problem = undefined;

		try {
			made = await ask('createCredential', { body: { kind: 'scan_token', label: name } });
			name = '';
			onchange();
		} catch (error) {
			problem = error;

			if (atName) {
				await tick();
				field?.focus();
			}
		} finally {
			busy = false;
		}
	}

	function done() {
		made = undefined;
		field?.focus();
	}
</script>

<form method="post" onsubmit={make} aria-labelledby="make-token">
	<h3 id="make-token">Make a scan token</h3>
	<p>A program with this token can start scans, for example after new books were uploaded. It can do nothing else.</p>
	<Field label="Name" name="label" autocomplete="off" hint="For example: uploads" bind:value={name} bind:this={field} error={atName ? explain(problem) : undefined} required />
	{#if problem && !atName}
		<Notice kind="danger">{explain(problem)}</Notice>
	{/if}
	<div><Button type="submit" busy={busy || !!made}>Make a token</Button></div>
</form>
{#if made}
	<Secret label={'Scan token for ' + made.credential.label} secret={made.token} ondone={done} />
{/if}

<style>
	form {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		width: 100%;
		max-width: 28rem;
	}

	h3, p {
		margin: 0;
	}

	p {
		color: var(--text-muted);
	}
</style>
