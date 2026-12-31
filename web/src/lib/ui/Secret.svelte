<script lang="ts">
	import { onMount } from 'svelte';
	import Button from './Button.svelte';

	// Shows a password or a token that the server gives out only once.
	let { label, secret, ondone }: { label: string; secret: string; ondone: () => void } = $props();

	const id = $props.id();
	let box: HTMLElement | undefined = $state();
	let copied = $state(false);

	onMount(() => box?.focus());

	async function copy() {
		// Selecting works everywhere. Browsers allow the second way only over HTTPS, and many people use Almagest at home without it.
		if (box) {
			getSelection()?.selectAllChildren(box);
		}

		try {
			await navigator.clipboard.writeText(secret);
			copied = true;
		} catch {
			// The text is selected now, so Ctrl+C or a long press copies it.
		}
	}
</script>

<div class="secret">
	<p {id}>{label}</p>
	<code bind:this={box} tabindex="-1" aria-labelledby={id}>{secret}</code>
	<p class="muted">It is shown only now. Write it down or copy it before you go on.</p>
	<div class="actions">
		<Button onclick={copy}>{copied ? 'Copied' : 'Copy'}</Button>
		<Button kind="primary" onclick={ondone}>I have it</Button>
	</div>
</div>

<style>
	.secret {
		display: grid;
		gap: var(--space-3);
		padding: var(--space-4);
		border: 1px solid var(--accent);
		border-radius: var(--radius-md);
		background: var(--surface);
	}

	p {
		margin: 0;
	}

	code {
		padding: var(--space-3);
		border-radius: var(--radius-md);
		background: var(--surface-raised);
		font-size: var(--text-body-lg);
		overflow-wrap: anywhere;
		user-select: all;
	}

	.muted {
		color: var(--text-muted);
	}

	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
</style>
