<script lang="ts">
	import type { HTMLInputAttributes } from 'svelte/elements';
	import Icon from './Icon.svelte';

	// $props.id() gives every field its own id, for example "c3". The label and the texts below are tied to it.
	const id = $props.id();
	let {
		label,
		name,
		type = 'text',
		autocomplete,
		hint,
		error,
		value = $bindable(),
		required = false,
		suggestions
	}: {
		label: string;
		name: string;
		type?: 'text' | 'password' | 'search' | 'email';
		autocomplete: HTMLInputAttributes['autocomplete'];
		hint?: string;
		error?: string;
		value: string;
		required?: boolean;
		// Words that the browser offers while somebody types.
		suggestions?: string[];
	} = $props();

	const hintId = id + '-hint';
	const errorId = id + '-error';
	const describedBy = $derived([hint && hintId, error && errorId].filter(Boolean).join(' ') || undefined);
	let input: HTMLInputElement;
	let shown = $state(false);

	// A form calls this to lead people to the field with the mistake.
	export function focus() {
		input?.focus();
	}
</script>

<div class="field">
	<label for={id}>{label}</label>
	<div class="control">
		<input
			{id}
			{name}
			type={type === 'password' && shown ? 'text' : type}
			{autocomplete}
			{required}
			list={suggestions && id + '-list'}
			autocapitalize="none"
			spellcheck={false}
			aria-describedby={describedBy}
			aria-invalid={error ? 'true' : undefined}
			bind:this={input}
			bind:value
		/>
		{#if suggestions}
			<datalist id={id + '-list'}>
				{#each suggestions as word (word)}
					<option value={word}></option>
				{/each}
			</datalist>
		{/if}
		{#if type === 'password'}
			<button type="button" aria-label="Show password" aria-pressed={shown} onclick={() => (shown = !shown)}>
				<Icon name={shown ? 'eye-off' : 'eye'} />
			</button>
		{/if}
	</div>
	{#if hint}
		<p id={hintId} class="hint">{hint}</p>
	{/if}
	{#if error}
		<p id={errorId} class="error"><Icon name="circle-alert" /> <span>{error}</span></p>
	{/if}
</div>

<style>
	.field {
		display: grid;
		/* 0 lets a field get narrower than the width that browsers give it by themselves. With large letters, a phone needs that. */
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-2);
		overflow-wrap: anywhere;
	}

	label {
		width: fit-content;
		font-weight: 600;
	}

	.control {
		display: flex;
		gap: var(--space-2);
	}

	input, button {
		min-height: var(--tap-min);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-md);
		background: var(--field-fill, var(--surface));
		color: var(--text);
		font: inherit;
	}

	input {
		flex: 1;
		min-width: 0;
		padding: var(--space-2) var(--space-3);
		/* Some phones zoom in when an input uses text smaller than 1rem. */
		font-size: max(1rem, 1em);
	}

	button {
		display: grid;
		place-items: center;
		min-width: var(--tap-min);
		padding: var(--space-2);
		cursor: pointer;
	}

	button[aria-pressed='true'] {
		background: var(--surface-raised);
	}

	p {
		margin: 0;
	}

	.hint {
		color: var(--text-muted);
	}

	.error {
		display: flex;
		align-items: baseline;
		gap: var(--space-2);
		color: var(--danger);
	}
</style>
